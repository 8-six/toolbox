package main

import (
	"os"
	"path/filepath"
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
