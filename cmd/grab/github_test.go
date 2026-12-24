package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnknownProjectAndVersion(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")

	for _, target := range []string{"someone/ghost", toolProject + "@v9"} {
		_, err := computer.try(t, "install", "--yes", target)
		expectError(t, err, errNoReleaseOf)
	}
}

func TestRefusalsOfGitHub(t *testing.T) {
	for status, wanted := range map[int]error{
		http.StatusUnauthorized: errToken, http.StatusTooManyRequests: errRateLimit, http.StatusForbidden: errRateLimit,
		http.StatusBadGateway: errUnexpected,
	} {
		computer := newComputer(t)
		gitHub := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			if status == http.StatusForbidden {
				writer.Header().Set("X-Ratelimit-Remaining", "0")
			}

			writer.WriteHeader(status)
		}))
		computer.program.apiURL = gitHub.URL

		_, err := computer.try(t, "install", "--yes", toolProject)
		expectError(t, err, wanted)
		gitHub.Close()
	}
}

func TestIncompleteDownload(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.releases[toolProject][0].Assets[0].SizeBytes++

	output, err := computer.try(t, "install", "--yes", toolProject)
	expectError(t, err, errSome)
	expectText(t, output, "the download is incomplete")
}

func TestTokenGoesOnlyToGitHub(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	t.Setenv("GH_TOKEN", "secret")

	var received []string

	storage := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		received = append(received, request.Header.Get("Authorization"))

		computer.serve(writer, request)
	}))
	defer storage.Close()

	file := &computer.releases[toolProject][0].Assets[0]
	file.Address = strings.Replace(file.Address, computer.gitHub.URL, storage.URL, 1)

	computer.run(t, "install", "--yes", toolProject)

	if len(received) != 1 || received[0] != "" {
		t.Errorf("the other server received %q", received)
	}
}
