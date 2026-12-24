package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const passwords = "admin_password secret-admin\nuser_password secret-guest\n"

type fakeComputer struct {
	program *program
	output  strings.Builder
	state   string
	port    string
}

// newComputer puts fake podman and tailscale commands on PATH and answers Neko's health check.
func newComputer(t *testing.T, config string) *fakeComputer {
	t.Helper()

	health := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(health.Close)

	registry := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/token" {
			_, _ = writer.Write([]byte(`{"token":"anonymous"}`))
		}

		writer.Header().Set("Docker-Content-Digest", "sha256:new")
	}))
	t.Cleanup(registry.Close)

	_, port, err := net.SplitHostPort(health.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	binaries, err := filepath.Abs("testdata/bin")
	if err != nil {
		t.Fatal(err)
	}

	computer := &fakeComputer{state: t.TempDir(), port: port}
	computer.program = &program{
		stdin:             strings.NewReader(""),
		stdout:            &computer.output,
		stderr:            &computer.output,
		directories:       directories{config: t.TempDir(), data: t.TempDir(), state: filepath.Join(t.TempDir(), "neko")},
		deviceDirectories: []string{t.TempDir()},
		registryURL:       registry.URL,
	}

	t.Setenv("PATH", binaries+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_STATE", computer.state)
	computer.write(t, filepath.Join(computer.state, "tailnet"), `{"BackendState":"Stopped"}`)
	computer.configure(t, config)

	return computer
}

func (computer *fakeComputer) write(t *testing.T, path, content string) {
	t.Helper()

	err := os.WriteFile(path, []byte(content), privateFile)
	if err != nil {
		t.Fatal(err)
	}
}

func (computer *fakeComputer) read(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func (computer *fakeComputer) configure(t *testing.T, config string) {
	t.Helper()
	computer.write(t, computer.program.directories.configFile(), passwords+"http_port "+computer.port+"\n"+config)
}

func (computer *fakeComputer) connectTailnet(t *testing.T) {
	t.Helper()
	computer.write(t, filepath.Join(computer.state, "tailnet"), connectedTailnet)
}

func (computer *fakeComputer) servedPort(port int) string {
	return filepath.Join(computer.state, "served", strconv.Itoa(port))
}

func (computer *fakeComputer) installNvidia(t *testing.T) {
	t.Helper()
	computer.write(t, filepath.Join(computer.program.deviceDirectories[0], "nvidia.yaml"), "kind: nvidia.com/gpu\n")
}

func (computer *fakeComputer) run(t *testing.T, args ...string) string {
	t.Helper()

	output, err := computer.try(t, args...)
	if err != nil {
		t.Fatalf("neko %s: %v", strings.Join(args, " "), err)
	}

	return output
}

func (computer *fakeComputer) try(t *testing.T, args ...string) (string, error) {
	t.Helper()
	computer.output.Reset()

	err := computer.program.run(t.Context(), args)

	return computer.output.String(), err
}

func (computer *fakeComputer) calls(t *testing.T, prefix string) []string {
	t.Helper()

	var matching []string

	for line := range strings.Lines(computer.read(t, filepath.Join(computer.state, "calls"))) {
		if strings.HasPrefix(line, prefix) {
			matching = append(matching, strings.TrimSpace(line))
		}
	}

	return matching
}

func (computer *fakeComputer) onlyStart(t *testing.T) string {
	t.Helper()

	starts := computer.calls(t, "podman run --detach")
	if len(starts) != 1 {
		t.Fatalf("got %d container starts, want 1: %q", len(starts), starts)
	}

	return starts[0]
}

func expectContains(t *testing.T, got string, wants ...string) {
	t.Helper()

	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want it to contain %q", got, want)
		}
	}
}

func expectMissing(t *testing.T, got string, unwanted ...string) {
	t.Helper()

	for _, text := range unwanted {
		if strings.Contains(got, text) {
			t.Errorf("got %q, want it without %q", got, text)
		}
	}
}

func TestWrongArgumentsAreRefused(t *testing.T) {
	computer := newComputer(t, "")

	for _, args := range [][]string{{"start"}, {"up", "firefox"}, {"up", "--detach"}, {"down", "now"}, {"logs", "neko"}} {
		_, err := computer.try(t, args...)
		if err == nil {
			t.Errorf("neko %s did nothing wrong", strings.Join(args, " "))
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	computer := newComputer(t, "")

	for _, args := range [][]string{nil, {"help"}, {"--help"}} {
		expectContains(t, computer.run(t, args...),
			"up ", "down ", "logs ", "update ", "status ", "doctor ", "config ", "reset ")
	}
}
