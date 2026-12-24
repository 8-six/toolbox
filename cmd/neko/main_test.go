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

		if request.Method == http.MethodHead && request.Header.Get("Authorization") == "Bearer anonymous" &&
			strings.Contains(request.Header.Get("Accept"), "image.index") {
			writer.Header().Set("Docker-Content-Digest", "sha256:new")
		}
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
		firewallFile:      filepath.Join(t.TempDir(), "ufw.conf"),
		architecture:      architectureAmd64,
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
	return filepath.Join(computer.state, "served", "pc.example.ts.net:"+strconv.Itoa(port))
}

func (computer *fakeComputer) expectNotServed(t *testing.T) {
	t.Helper()

	target, err := os.ReadFile(computer.servedPort(defaultHTTPSPort))
	if err == nil && len(target) > 0 {
		t.Errorf("the tailnet still leads to %s", target)
	}
}

func (computer *fakeComputer) installNvidia(t *testing.T) {
	t.Helper()
	computer.write(t, filepath.Join(computer.program.deviceDirectories[0], "nvidia.yaml"), "kind: nvidia.com/gpu\n")
	computer.write(t, filepath.Join(computer.state, "driver"), "595.58.03\n")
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

// allCalls has every command in order, because some steps must come before others.
func (computer *fakeComputer) allCalls(t *testing.T) string {
	t.Helper()

	return computer.read(t, filepath.Join(computer.state, "calls"))
}

func (computer *fakeComputer) calls(t *testing.T, prefix string) []string {
	t.Helper()

	var matching []string

	for line := range strings.Lines(computer.allCalls(t)) {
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

// freePort returns a port that nothing used a moment ago, so that no test depends on what runs here.
func freePort(t *testing.T) string {
	t.Helper()

	var listen net.ListenConfig

	listener, err := listen.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	return port
}

func expectOrder(t *testing.T, text string, steps ...string) {
	t.Helper()

	for _, step := range steps {
		_, rest, isFound := strings.Cut(text, step)
		if !isFound {
			t.Fatalf("got no %q in time in %q", step, text)
		}

		text = rest
	}
}

func expectMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()

	details, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if got := details.Mode().Perm(); got != want {
		t.Errorf("got mode %v for %s, want %v", got, path, want)
	}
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

	for _, args := range [][]string{
		{"start"}, {"up", "firefox"}, {"up", "--detach"}, {"down", "now"}, {"logs", "neko"}, {"reset", "a", "b"},
	} {
		_, err := computer.try(t, args...)
		if err == nil {
			t.Errorf("neko %s did nothing wrong", strings.Join(args, " "))
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	computer := newComputer(t, "")

	for _, args := range [][]string{{}, {"help"}, {"--help"}} {
		expectContains(t, computer.run(t, args...),
			"up ", "down ", "logs ", "update ", "status ", "doctor ", "config ", "reset ")
	}
}

func TestCompletionOffersImages(t *testing.T) {
	computer := newComputer(t, "")

	for _, args := range [][]string{{"up", "--image", ""}, {"reset", ""}} {
		output := computer.run(t, append([]string{"__complete"}, args...)...)
		expectContains(t, output, "firefox\n", "chrome\n", "ShellCompDirectiveNoFileComp")
	}

	expectContains(t, computer.run(t, "__complete", "down", ""), "ShellCompDirectiveNoFileComp")
	expectContains(t, computer.run(t, "completion", "bash"), "bash completion V2 for neko")
}
