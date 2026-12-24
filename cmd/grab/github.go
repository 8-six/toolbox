package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	apiTimeout          = 30 * time.Second
	tokenTimeout        = 5 * time.Second
	largestTextFileSize = 4 << 20
)

var (
	errNotFound    = errors.New("not found")
	errToken       = errors.New("GitHub refused your login; run gh auth login again")
	errRateLimit   = errors.New("GitHub allows no more requests for now; run gh auth login to get a higher limit")
	errUnexpected  = errors.New("unexpected answer")
	errIncomplete  = errors.New("the download is incomplete")
	errTooLarge    = errors.New("too large")
	errNoReleaseOf = errors.New("no release")
)

// release is what grab reads of a release in the API of GitHub.
type release struct {
	Version   string    `json:"tag_name"`
	Published time.Time `json:"published_at"`
	Assets    []asset   `json:"assets"`
}

type asset struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size"`
	Digest    string `json:"digest"`
	// Address needs the token for a private project. Download does not count against the limit of requests.
	Address  string `json:"url"`
	Download string `json:"browser_download_url"`
}

// githubToken returns the token of the environment or of GitHub CLI, or nothing.
func githubToken(ctx context.Context) string {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := os.Getenv(name); token != "" {
			return token
		}
	}

	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	defer cancel()

	output, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(output))
}

// findRelease returns the release with a version, or the latest one that is not a prerelease.
func (program *program) findRelease(ctx context.Context, project repository, version string) (release, error) {
	address := program.apiURL + "/repos/" + project.String() + "/releases/"
	if version == "" {
		address += "latest"
	} else {
		address += "tags/" + url.PathEscape(version)
	}

	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()

	var found release

	err := program.readJSON(ctx, address, &found)
	if errors.Is(err, errNotFound) {
		if version == "" {
			return release{}, fmt.Errorf("%s: %w; for a prerelease, add its version after an @", project, errNoReleaseOf)
		}

		return release{}, fmt.Errorf("%s: %w with the version %s", project, errNoReleaseOf, version)
	}

	if err != nil {
		return release{}, fmt.Errorf("%s: %w", project, err)
	}

	return found, nil
}

// hasAttestation is false when GitHub does not answer, since most projects have none.
func (program *program) hasAttestation(ctx context.Context, project repository, hashes fileHashes) bool {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()

	var found struct {
		Attestations []json.RawMessage `json:"attestations"`
	}

	err := program.readJSON(ctx, program.apiURL+"/repos/"+project.String()+"/attestations/sha256:"+hashes.sha256+
		"?predicate_type=provenance", &found)

	return err == nil && len(found.Attestations) > 0
}

func (program *program) readJSON(ctx context.Context, address string, result any) error {
	response, err := program.get(ctx, address, "application/vnd.github+json")
	if err != nil {
		return err
	}
	defer response.Body.Close()

	err = json.NewDecoder(response.Body).Decode(result)
	if err != nil {
		return fmt.Errorf("read %s: %w", address, err)
	}

	return nil
}

func (program *program) readAsset(ctx context.Context, file asset) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()

	response, err := program.getAsset(ctx, file)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	return io.ReadAll(io.LimitReader(response.Body, largestTextFileSize))
}

// download has no deadline, because the user watches its progress.
func (program *program) download(ctx context.Context, file asset, name string, progress io.Writer) error {
	response, err := program.getAsset(ctx, file)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	output, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, privateFile)
	if err != nil {
		return err
	}

	size, err := io.Copy(io.MultiWriter(output, progress), io.LimitReader(response.Body, file.SizeBytes+1))

	err = errors.Join(err, output.Close())
	if err != nil {
		return fmt.Errorf("download %s: %w", file.Name, err)
	}

	if size != file.SizeBytes {
		return fmt.Errorf("%w: %s", errIncomplete, file.Name)
	}

	return nil
}

func (program *program) getAsset(ctx context.Context, file asset) (*http.Response, error) {
	address := file.Download
	if program.token != "" {
		address = file.Address
	}

	return program.get(ctx, address, "application/octet-stream")
}

func (program *program) get(ctx context.Context, address, accept string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "grab")

	// The client drops the token when GitHub redirects to its storage.
	if program.token != "" && strings.HasPrefix(address, program.apiURL+"/") {
		request.Header.Set("Authorization", "Bearer "+program.token)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}

	if response.StatusCode == http.StatusOK {
		return response, nil
	}

	defer response.Body.Close()

	switch {
	case response.StatusCode == http.StatusNotFound:
		return nil, errNotFound
	case response.StatusCode == http.StatusUnauthorized:
		return nil, errToken
	case response.StatusCode == http.StatusTooManyRequests, response.Header.Get("X-Ratelimit-Remaining") == "0":
		return nil, errRateLimit
	default:
		return nil, fmt.Errorf("%w: %s from %s", errUnexpected, response.Status, request.URL.Host)
	}
}
