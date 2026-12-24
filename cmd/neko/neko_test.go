package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const connectedTailnet = `{
	"BackendState": "Running",
	"CertDomains": ["pc.example.ts.net"],
	"Self": {"DNSName": "pc.example.ts.net.", "TailscaleIPs": ["100.64.0.7", "fd7a::7"]}
}`

const otherServe = `{
	"TCP": {"8443": {}},
	"Web": {"pc.example.ts.net:8443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:1"}}}}
}`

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

func TestUpCreatesPrivateConfigWithNewPasswords(t *testing.T) {
	computer := newComputer(t, "")
	path := computer.program.directories.configFile()

	err := os.Remove(path)
	if err != nil {
		t.Fatal(err)
	}

	_, err = computer.program.prepareConfig()
	if err != nil {
		t.Fatal(err)
	}

	config, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(config.adminPassword) != 19 || len(config.userPassword) != 19 || config.adminPassword == config.userPassword {
		t.Errorf("got passwords %q and %q", config.adminPassword, config.userPassword)
	}

	if config.persist || config.guestControl {
		t.Error("a new configuration keeps the profile or lets guests take control")
	}

	details, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if details.Mode().Perm() != 0o600 {
		t.Errorf("got mode %v, want 0600", details.Mode().Perm())
	}
}

func TestUpAddsOnlyTheMissingPassword(t *testing.T) {
	computer := newComputer(t, "")
	path := computer.program.directories.configFile()
	original := "# mine\nadmin_password chosen\nhttp_port " + computer.port
	computer.write(t, path, original)
	computer.run(t, "up")

	expectContains(t, computer.read(t, path), original+"\nuser_password ")
	expectContains(t, computer.read(t, computer.program.directories.settings()), `"admin_password":"chosen"`)
}

func TestUpServesOnlyTheTailnetAndThisComputer(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)

	output := computer.run(t, "up")
	start := computer.onlyStart(t)

	expectContains(t, output, "https://pc.example.ts.net:8443\nhttp://localhost:"+computer.port)
	expectContains(t, start,
		"--publish=127.0.0.1:"+computer.port+":8080 ",
		"--publish=100.64.0.7:59000:59000/udp",
		"--env=NEKO_WEBRTC_NAT1TO1=100.64.0.7",
		"ghcr.io/m1k1o/neko/firefox:3",
	)
	expectMissing(t, start, "secret-")
	expectContains(t, computer.read(t, computer.servedPort(8443)), "http://127.0.0.1:"+computer.port)
	expectContains(t, computer.read(t, computer.program.directories.settings()), `"locked_controls":true`)
}

func TestUpFallsBackToThisComputer(t *testing.T) {
	tests := map[string]struct {
		prepare func(t *testing.T, computer *fakeComputer)
		want    string
	}{
		"Tailscale is off": {
			prepare: func(*testing.T, *fakeComputer) {},
			want:    "run tailscale up",
		},
		"HTTPS is off": {
			prepare: func(t *testing.T, computer *fakeComputer) {
				t.Helper()
				computer.write(t, filepath.Join(computer.state, "tailnet"), `{"BackendState":"Running"}`)
			},
			want: "HTTPS is off in the tailnet",
		},
		"the user is not the operator": {
			prepare: func(t *testing.T, computer *fakeComputer) {
				t.Helper()
				computer.connectTailnet(t)
				t.Setenv("FAKE_SERVE_DENIED", "1")
			},
			want: "pkexec tailscale set --operator=$USER",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "")
			test.prepare(t, computer)

			output := computer.run(t, "up")

			expectContains(t, output, "Only this computer can connect: ", test.want)
			expectMissing(t, output, "https://pc")
			expectContains(t, computer.onlyStart(t), "--publish=127.0.0.1:59000:59000/udp")

			computer.configure(t, "tailscale on")

			_, err := computer.try(t, "up")
			if err == nil {
				t.Error("tailscale on started without Tailscale")
			}
		})
	}
}

func TestUpRefusesPortOfAnotherService(t *testing.T) {
	tests := map[string]string{
		"another proxy": otherServe,
		"raw TCP":       `{"TCP":{"8443":{"TCPForward":"127.0.0.1:22"}}}`,
		"Funnel":        `{"AllowFunnel":{"pc.example.ts.net:8443":true}}`,
	}

	for name, serve := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "")
			computer.connectTailnet(t)
			computer.write(t, filepath.Join(computer.state, "serve"), serve)

			_, err := computer.try(t, "up")
			if err == nil {
				t.Fatal("took a port that belongs to something else")
			}

			if got := computer.calls(t, "tailscale serve --"); len(got) != 0 {
				t.Errorf("changed the serve configuration: %q", got)
			}
		})
	}
}

func TestUpRestartsOnlyWhenSomethingChanged(t *testing.T) {
	computer := newComputer(t, "")
	computer.run(t, "up")
	computer.run(t, "up")
	computer.onlyStart(t)

	computer.configure(t, "guest_control yes")
	computer.run(t, "up")

	if starts := computer.calls(t, "podman run --detach"); len(starts) != 2 {
		t.Errorf("got %d starts after a change, want 2", len(starts))
	}

	expectContains(t, computer.read(t, computer.program.directories.settings()), `"locked_controls":false`)
}

func TestUpReportsContainerThatStops(t *testing.T) {
	computer := newComputer(t, "")
	computer.configure(t, "http_port 1024")
	t.Setenv("FAKE_RUN_STATE", "exited")

	_, err := computer.try(t, "up")
	if err == nil || !strings.Contains(err.Error(), "neko stopped while starting") {
		t.Errorf("got error %v", err)
	}
}

func TestUpNeedsRootlessPodman(t *testing.T) {
	computer := newComputer(t, "")
	t.Setenv("FAKE_ROOTLESS", "false")

	_, err := computer.try(t, "up")
	if err == nil || !strings.Contains(err.Error(), "without sudo") {
		t.Errorf("got error %v", err)
	}
}

func TestUpUsesNvidia(t *testing.T) {
	computer := newComputer(t, "env NEKO_DESKTOP_SCREEN=1920x1080@60")
	computer.installNvidia(t)
	computer.run(t, "up")

	expectContains(t, computer.onlyStart(t), "--device=nvidia.com/gpu=all", "ghcr.io/m1k1o/neko/nvidia-firefox:3")
	expectContains(t, computer.read(t, computer.program.directories.settings()),
		`"codec":"h264"`, "framerate=60/1", "gop-size=60", "nvautogpuh264enc")
}

func TestUpKeepsVideoOptionsOfTheUser(t *testing.T) {
	computer := newComputer(t, "env NEKO_CAPTURE_VIDEO_CODEC=vp9")
	computer.installNvidia(t)
	computer.run(t, "up")

	expectMissing(t, computer.read(t, computer.program.directories.settings()), "capture")
}

func TestUpWithoutNvidiaExplainsWhy(t *testing.T) {
	computer := newComputer(t, "image vivaldi")
	computer.installNvidia(t)

	output := computer.run(t, "up")

	expectContains(t, output, "GPU off: this image has no NVIDIA version: vivaldi.")
	expectMissing(t, computer.onlyStart(t), "nvidia")

	computer.configure(t, "image vivaldi\ngpu nvidia")

	_, err := computer.try(t, "up")
	if err == nil {
		t.Error("gpu nvidia started without an NVIDIA image")
	}
}

func TestUpKeepsProfile(t *testing.T) {
	tests := map[string]struct {
		image        string
		hasNvidia    bool
		wantTarget   string
		wantPolicies map[string]any
	}{
		"Firefox": {
			image:      "firefox",
			wantTarget: "firefox:/home/neko/.mozilla/firefox/profile.default",
			wantPolicies: map[string]any{"policies": map[string]any{
				"DisableTelemetry":   true,
				"Homepage":           map[string]any{"StartPage": "previous-session"},
				"SanitizeOnShutdown": map[string]any{"Cache": false, "Cookies": false},
			}},
		},
		"Chrome": {
			image:      "chrome",
			wantTarget: "google-chrome:/home/neko/.config/google-chrome",
			wantPolicies: map[string]any{
				"DefaultCookiesSetting": 1, "ExtensionInstallBlocklist": []string{"*"}, "RestoreOnStartup": 1,
			},
		},
		"Chrome on NVIDIA": {
			image:      "chrome",
			hasNvidia:  true,
			wantTarget: "google-chrome:/home/neko/.config/chromium",
			wantPolicies: map[string]any{
				"DefaultCookiesSetting": 1, "ExtensionInstallBlocklist": []string{"*"}, "RestoreOnStartup": 1,
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "persist yes\nimage "+test.image)
			if test.hasNvidia {
				computer.installNvidia(t)
			}

			computer.run(t, "up")
			expectContains(t, computer.onlyStart(t), test.wantTarget)

			want, err := json.MarshalIndent(test.wantPolicies, "", "  ")
			if err != nil {
				t.Fatal(err)
			}

			if got := computer.read(t, computer.program.directories.policies()); got != string(want) {
				t.Errorf("got policies %s, want %s", got, want)
			}
		})
	}
}

func TestUpUnlocksChromiumProfile(t *testing.T) {
	computer := newComputer(t, "persist yes\nimage chromium")
	profile := filepath.Join(computer.program.directories.data, "chromium")
	lock := filepath.Join(profile, "SingletonLock")

	err := os.MkdirAll(profile, privateDirectory)
	if err != nil {
		t.Fatal(err)
	}

	// Chromium's lock points to a process, not to a file.
	err = os.Symlink("neko-42", lock)
	if err != nil {
		t.Fatal(err)
	}

	computer.run(t, "up")

	_, err = os.Lstat(lock)
	if !os.IsNotExist(err) {
		t.Errorf("got %v, want the lock removed", err)
	}
}

func TestDownUndoesUp(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")

	// The port changed since `up`, and `down` still has to free the old one.
	computer.configure(t, "https_port 9443")
	computer.run(t, "down")

	for _, path := range []string{
		filepath.Join(computer.state, "container"),
		computer.servedPort(8443),
		computer.program.directories.state,
	} {
		_, err := os.Stat(path)
		if !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", path, err)
		}
	}
}

func TestUpFreesOldHTTPSPort(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")
	computer.configure(t, "https_port 9443")
	computer.run(t, "up")

	_, err := os.Stat(computer.servedPort(8443))
	if !os.IsNotExist(err) {
		t.Errorf("the tailnet still serves the old port: %v", err)
	}

	expectContains(t, computer.read(t, computer.servedPort(9443)), "http://127.0.0.1:"+computer.port)
}

func TestDownFreesPortAfterTailscaleReturns(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")

	computer.write(t, filepath.Join(computer.state, "tailnet"), `{"BackendState":"Stopped"}`)
	t.Setenv("FAKE_SERVE_DENIED", "1")
	computer.run(t, "up")

	t.Setenv("FAKE_SERVE_DENIED", "")
	computer.run(t, "down")

	_, err := os.Stat(computer.servedPort(8443))
	if !os.IsNotExist(err) {
		t.Errorf("the tailnet still serves the page: %v", err)
	}
}

func TestDownKeepsServeOfOthers(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")

	computer.write(t, filepath.Join(computer.state, "serve"), otherServe)
	computer.run(t, "down")

	if got := computer.calls(t, "tailscale serve --https"); len(got) != 0 {
		t.Errorf("changed the serve configuration of another service: %q", got)
	}
}

func TestResetAsksFirst(t *testing.T) {
	for answer, wantDeleted := range map[string]bool{"y\n": true, "n\n": false, "": false} {
		t.Run(fmt.Sprintf("answer %q", answer), func(t *testing.T) {
			computer := newComputer(t, "")
			profile := filepath.Join(computer.program.directories.data, "google-chrome")

			err := os.MkdirAll(profile, privateDirectory)
			if err != nil {
				t.Fatal(err)
			}

			computer.program.stdin = strings.NewReader(answer)
			computer.run(t, "reset", "chrome")

			_, err = os.Stat(profile)
			if os.IsNotExist(err) != wantDeleted {
				t.Errorf("got %v, want deleted %t", err, wantDeleted)
			}
		})
	}
}

func TestResetRefusesWhileRunning(t *testing.T) {
	computer := newComputer(t, "")
	computer.run(t, "up")

	_, err := computer.try(t, "reset")
	if err == nil {
		t.Error("reset ran under a running browser")
	}
}

func TestConfigHidesSecrets(t *testing.T) {
	computer := newComputer(t, "env NEKO_SESSION_API_TOKEN=secret-token")

	output := computer.run(t, "config")

	expectMissing(t, output, "secret-")
	expectContains(t, output, "admin_password ********", "--env=NEKO_SESSION_API_TOKEN=********")
}

func TestStatusFindsUpdate(t *testing.T) {
	computer := newComputer(t, "")
	computer.run(t, "up")
	expectContains(t, computer.run(t, "status"), "(3.2.0, released 2026-10-15)", "GPU: off", "Update: none")

	computer.write(t, filepath.Join(computer.state, "image"), `[{"Id":"old","RepoDigests":["x@sha256:old"]}]`)
	expectContains(t, computer.run(t, "status"), "Update: available, run neko update")
}

func TestDoctorFailsOnlyForWhatIsRequired(t *testing.T) {
	computer := newComputer(t, "http_port 18080")

	output := computer.run(t, "doctor")
	expectContains(t, output, "Podman     ok", "Ports      ok", "NVIDIA     no NVIDIA device", "run tailscale up")

	computer.configure(t, "http_port 18080\ngpu nvidia")

	_, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed without the GPU that neko.conf requires")
	}
}

func TestDoctorFindsReadablePasswords(t *testing.T) {
	computer := newComputer(t, "http_port 18080")

	err := os.Chmod(computer.program.directories.configFile(), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	output, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed with a public neko.conf")
	}

	expectContains(t, output, "run chmod 600")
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
