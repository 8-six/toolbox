package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	toolProject = "someone/tool"
	toolAsset   = "tool-1.0-linux-amd64.tar.gz"
)

// fakeComputer runs grab in a temporary home, against a GitHub that has only what the test publishes.
type fakeComputer struct {
	program  *program
	output   bytes.Buffer
	gitHub   *httptest.Server
	releases map[string][]release
	files    map[string][]byte
	attested map[string]bool
	home     string
}

func newComputer(t *testing.T) *fakeComputer {
	t.Helper()

	computer := &fakeComputer{
		releases: map[string][]release{},
		files:    map[string][]byte{},
		attested: map[string]bool{},
		home:     t.TempDir(),
	}
	computer.gitHub = httptest.NewServer(http.HandlerFunc(computer.serve))
	t.Cleanup(computer.gitHub.Close)

	t.Setenv("HOME", computer.home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("PATH", computer.path("tools")+":"+computer.path(".local/bin")+":"+os.Getenv("PATH"))
	computer.write(t, "tools/gh", "#!/bin/sh\nexit 1\n")

	found, err := findDirectories()
	if err != nil {
		t.Fatal(err)
	}

	computer.program = &program{
		stdin:        strings.NewReader(""),
		stdout:       &computer.output,
		stderr:       &computer.output,
		directories:  found,
		architecture: architectureAmd64,
		apiURL:       computer.gitHub.URL,
	}

	// The versions are read-only, and the test has to delete them.
	t.Cleanup(func() {
		err := removeProtected(found.data)
		if err != nil {
			t.Error(err)
		}
	})

	return computer
}

func (computer *fakeComputer) serve(writer http.ResponseWriter, request *http.Request) {
	parts := strings.Split(strings.Trim(request.URL.Path, "/"), "/")

	if parts[0] == "files" {
		_, _ = writer.Write(computer.files[request.URL.Path])

		return
	}

	if parts[3] == "attestations" {
		answer := `{"attestations":[]}`
		if computer.attested[strings.Join(parts[1:3], "/")] {
			answer = `{"attestations":[{}]}`
		}

		_, _ = writer.Write([]byte(answer))

		return
	}

	releases := computer.releases[strings.ToLower(strings.Join(parts[1:3], "/"))]

	for index := range releases {
		candidate := releases[len(releases)-1-index]

		if parts[4] == "latest" || parts[4] == "tags" && candidate.Version == parts[5] {
			err := json.NewEncoder(writer).Encode(candidate)
			if err != nil {
				panic(err)
			}

			return
		}
	}

	http.NotFound(writer, request)
}

// publish adds a release, newer than those before it.
func (computer *fakeComputer) publish(project, version string, files map[string][]byte) {
	published := release{
		Version:   version,
		Published: time.Date(2026, 1, 1+len(computer.releases[project]), 0, 0, 0, 0, time.UTC),
	}

	for name, content := range files {
		path := "/files/" + project + "/" + version + "/" + name
		digest := sha256.Sum256(content)
		computer.files[path] = content
		published.Assets = append(published.Assets, asset{
			Name:      name,
			SizeBytes: int64(len(content)),
			Digest:    "sha256:" + hex.EncodeToString(digest[:]),
			Address:   computer.gitHub.URL + path,
			Download:  computer.gitHub.URL + path,
		})
	}

	computer.releases[project] = append(computer.releases[project], published)
}

func (computer *fakeComputer) publishTool(t *testing.T, version string) {
	t.Helper()
	computer.publish(toolProject, "v"+version, map[string][]byte{
		"tool-" + version + "-linux-amd64.tar.gz": tarball(t, map[string]string{"tool-" + version + "/tool": fakeELF(t)}),
	})
}

func (computer *fakeComputer) path(name string) string {
	return filepath.Join(computer.home, name)
}

func (computer *fakeComputer) write(t *testing.T, name, content string) {
	t.Helper()

	err := os.MkdirAll(filepath.Dir(computer.path(name)), directoryMode)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(computer.path(name), []byte(content), programMode)
	if err != nil {
		t.Fatal(err)
	}
}

func (computer *fakeComputer) read(t *testing.T, name string) string {
	t.Helper()

	content, err := os.ReadFile(computer.path(name))
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func (computer *fakeComputer) exists(name string) bool {
	_, err := os.Stat(computer.path(name))

	return err == nil
}

func (computer *fakeComputer) try(t *testing.T, args ...string) (string, error) {
	t.Helper()
	computer.output.Reset()

	computer.program.isYes = false
	computer.program.isJSON = false

	err := computer.program.run(t.Context(), args)

	return computer.output.String(), err
}

func (computer *fakeComputer) run(t *testing.T, args ...string) string {
	t.Helper()

	output, err := computer.try(t, args...)
	if err != nil {
		t.Fatalf("grab %s: %v\n%s", strings.Join(args, " "), err, output)
	}

	return output
}

func (computer *fakeComputer) expectVersion(t *testing.T, version string) {
	t.Helper()

	if output := computer.run(t, "list"); !strings.HasPrefix(output, "tool "+version) {
		t.Errorf("grab list = %q, want version %s", output, version)
	}

	target, err := filepath.EvalSymlinks(computer.path(".local/bin/tool"))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(target, "/"+version+"-") {
		t.Errorf("the command leads to %s, want version %s", target, version)
	}
}

func expectText(t *testing.T, output string, wanted ...string) {
	t.Helper()

	for _, text := range wanted {
		if !strings.Contains(output, text) {
			t.Errorf("%q is missing from:\n%s", text, output)
		}
	}
}

func expectError(t *testing.T, err, wanted error) {
	t.Helper()

	if !errors.Is(err, wanted) {
		t.Errorf("error = %v, want %v", err, wanted)
	}
}

// fakeELF has only the header, which is all that grab reads of a program without libraries.
func fakeELF(t *testing.T) string {
	t.Helper()

	header := elf.Header64{
		Ident:   [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:    uint16(elf.ET_EXEC),
		Machine: uint16(elf.EM_X86_64),
		Version: uint32(elf.EV_CURRENT),
	}

	var content bytes.Buffer

	err := binary.Write(&content, binary.LittleEndian, header)
	if err != nil {
		t.Fatal(err)
	}

	return content.String()
}

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()

	headers := make([]tar.Header, 0, len(files))
	for name, content := range files {
		headers = append(headers, tar.Header{Name: name, Mode: programMode, Size: int64(len(content))})
	}

	return tarballOf(t, headers, files)
}

func tarballOf(t *testing.T, headers []tar.Header, files map[string]string) []byte {
	t.Helper()

	var content bytes.Buffer

	compressed := gzip.NewWriter(&content)
	writer := tar.NewWriter(compressed)

	for index := range headers {
		err := writer.WriteHeader(&headers[index])
		if err != nil {
			t.Fatal(err)
		}

		_, err = writer.Write([]byte(files[headers[index].Name]))
		if err != nil {
			t.Fatal(err)
		}
	}

	err := errors.Join(writer.Close(), compressed.Close())
	if err != nil {
		t.Fatal(err)
	}

	return content.Bytes()
}

func TestTabCompletesInstalledProjects(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject)

	for args, isCompleted := range map[string]bool{
		"upgrade t": true, "remove T": true, "info x": false, "upgrade tool t": false, "install t": false,
	} {
		words := strings.Split(args, " ")
		output := computer.run(t, append([]string{"__complete"}, words...)...)

		if strings.Contains(output, "tool\tsomeone/tool v1.0\n") != isCompleted {
			t.Errorf("Tab after %q shows %q", args, output)
		}
	}
}

func TestCompletionScriptsExist(t *testing.T) {
	computer := newComputer(t)

	for _, shell := range []string{"bash", "zsh", "fish"} {
		expectText(t, computer.run(t, "completion", shell), "grab")
	}
}

func TestAssetNeedsASingleProject(t *testing.T) {
	_, err := newComputer(t).try(t, "install", "--asset", "*musl*", "a/b", "c/d")
	expectError(t, err, errOneProject)
}
