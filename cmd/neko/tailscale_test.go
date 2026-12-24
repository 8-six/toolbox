package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// 127.0.0.7 stands for the Tailscale address, because the computer must have it.
const connectedTailnet = `{
	"BackendState": "Running",
	"CertDomains": ["pc.example.ts.net"],
	"Self": {"DNSName": "pc.example.ts.net.", "TailscaleIPs": ["fd7a::7", "127.0.0.7"]}
}`

const otherServe = `{
	"TCP": {"8443": {"HTTPS": true}},
	"Web": {"pc.example.ts.net:8443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:1"}}}}
}`

func TestUpFallsBackToThisComputer(t *testing.T) {
	tests := map[string]struct {
		prepare func(t *testing.T, computer *fakeComputer)
		want    string
	}{
		"Tailscale is off": {
			prepare: func(*testing.T, *fakeComputer) {},
			want:    "run tailscale up",
		},
		"nobody signed in": {
			prepare: func(t *testing.T, computer *fakeComputer) {
				t.Helper()
				computer.write(t, filepath.Join(computer.state, "tailnet"),
					strings.Replace(connectedTailnet, "Running", "NeedsLogin", 1))
			},
			want: "run tailscale up",
		},
		"the address is not on this computer": {
			prepare: func(t *testing.T, computer *fakeComputer) {
				t.Helper()
				computer.write(t, filepath.Join(computer.state, "tailnet"),
					strings.Replace(connectedTailnet, "127.0.0.7", "192.0.2.7", 1))
			},
			want: "the Tailscale address is not on this computer",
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
			computer.onlyStart(t)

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
		"a terminal":    `{"Foreground":{"a":{"TCP":{"8443":{"HTTPS":true}}}}}`,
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

func TestUpFreesOldHTTPSPort(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")
	computer.configure(t, "https_port 9443")
	computer.run(t, "up")

	computer.expectNotServed(t)

	expectContains(t, computer.read(t, computer.servedPort(9443)), "http://127.0.0.1:"+computer.port)
}

func TestDownFreesPortAfterTailscaleReturns(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")

	computer.write(t, filepath.Join(computer.state, "tailnet"), strings.Replace(connectedTailnet, "Running", "Stopped", 1))
	t.Setenv("FAKE_SERVE_DENIED", "1")
	computer.run(t, "up")

	t.Setenv("FAKE_SERVE_DENIED", "")
	computer.run(t, "down")

	computer.expectNotServed(t)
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

func TestUpSharesPortWithoutConflict(t *testing.T) {
	const site = `{"TCP":{"8443":{"HTTPS":true}},"Web":{%q:{"Handlers":{%q:{"Proxy":"x"}}}}}`

	tests := map[string]string{
		"another path":         fmt.Sprintf(site, "pc.example.ts.net:8443", "/foo"),
		"an old name":          fmt.Sprintf(site, "old.example.ts.net:8443", "/"),
		"Funnel turned off":    `{"AllowFunnel":{"pc.example.ts.net:8443":false}}`,
		"Funnel elsewhere":     `{"AllowFunnel":{"pc.example.ts.net:443":true}}`,
		"a terminal elsewhere": `{"Foreground":{"a":{"TCP":{"443":{"HTTPS":true}}}}}`,
	}

	for name, serve := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "")
			computer.connectTailnet(t)
			computer.write(t, filepath.Join(computer.state, "serve"), serve)

			expectContains(t, computer.run(t, "up"), "https://pc.example.ts.net:8443")
		})
	}
}

func TestUpServesOnlyAfterNekoAnswers(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")
	expectOrder(t, computer.allCalls(t), "podman run --detach", "tailscale serve --bg")
}

func TestUpNeverServesAnotherProgram(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	t.Setenv("FAKE_RUN_ERROR", "address already in use")

	_, err := computer.try(t, "up")
	if err == nil {
		t.Fatal("started on a port in use")
	}

	if got := computer.calls(t, "tailscale serve --bg"); len(got) != 0 {
		t.Errorf("served the port of another program: %q", got)
	}
}

func TestUpStopsServingOldPortBeforeReplacingContainer(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")
	computer.configure(t, "guest_control yes")
	t.Setenv("FAKE_RUN_ERROR", "no space left")

	_, err := computer.try(t, "up")
	if err == nil {
		t.Fatal("ignored a container that did not start")
	}

	computer.expectNotServed(t)
}

func TestUpServesAgainWithoutRestart(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	t.Setenv("FAKE_SERVE_DENIED", "1")
	computer.run(t, "up")

	t.Setenv("FAKE_SERVE_DENIED", "")
	expectContains(t, computer.run(t, "up"), "https://pc.example.ts.net:8443")
	expectContains(t, computer.run(t, "status"), "https://pc.example.ts.net:8443")
	computer.onlyStart(t)
}

func TestUpMovesItsOwnPage(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")

	// Tailscale refuses to remove the old target, which must still count as ours.
	computer.write(t, filepath.Join(computer.state, "serve"),
		strings.Replace(otherServe, "http://127.0.0.1:1", "http://127.0.0.1:"+computer.port, 1))

	health := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(health.Close)

	computer.configure(t, "http_port "+health.URL[strings.LastIndex(health.URL, ":")+1:])
	expectContains(t, computer.run(t, "up"), "https://pc.example.ts.net:8443")
}

func TestDownWorksAfterRename(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")

	computer.write(t, filepath.Join(computer.state, "tailnet"), strings.ReplaceAll(connectedTailnet, "pc.", "desk."))
	expectContains(t, computer.run(t, "down"), "neko is stopped.")
}

func TestDownWithoutPermissionStopsAndTriesAgain(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "up")
	t.Setenv("FAKE_SERVE_DENIED", "1")

	_, err := computer.try(t, "down")
	if err == nil {
		t.Fatal("did not say that the address is still served")
	}

	expectContains(t, err.Error(), "neko is stopped, but", operatorHint)
	expectContains(t, computer.run(t, "status"), "neko is not running.")

	t.Setenv("FAKE_SERVE_DENIED", "")
	computer.run(t, "down")

	computer.expectNotServed(t)
}

func TestCheckOperator(t *testing.T) {
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}

	preferences := tailscalePreferences{OperatorUser: current.Username}

	err = preferences.checkOperator()
	if err != nil {
		t.Errorf("refused the operator: %v", err)
	}

	preferences.OperatorUser = "someone-else"

	err = preferences.checkOperator()
	if isRoot := current.Uid == "0"; (err == nil) != isRoot {
		t.Errorf("got error %v, want one unless root", err)
	}
}

func TestNothingIsServedWithoutTailscaleInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	err := stopServing(t.Context(), servedPage{Port: 8443, Target: "http://127.0.0.1:8080"})
	if err != nil {
		t.Errorf("got error %v", err)
	}
}
