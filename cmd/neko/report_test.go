package main

import (
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"testing"
)

func TestConfigHidesSecrets(t *testing.T) {
	computer := newComputer(t, "env NEKO_SESSION_API_TOKEN=secret-token")

	output := computer.run(t, "config")

	expectMissing(t, output, "secret-")
	expectContains(t, output, "admin_password ********", "--env=NEKO_SESSION_API_TOKEN=********")
}

func TestDoctorFailsOnlyForWhatIsRequired(t *testing.T) {
	computer := newComputer(t, "http_port "+freePort(t)+"\nwebrtc_port "+freePort(t))

	output := computer.run(t, "doctor")
	expectContains(t, output, "Podman     ok", "Ports      ok", "NVIDIA     no NVIDIA device", "run tailscale up")

	computer.configure(t, "gpu nvidia\nhttp_port "+freePort(t)+"\nwebrtc_port "+freePort(t))

	_, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed without the GPU that neko.conf requires")
	}
}

func TestDoctorFindsReadablePasswords(t *testing.T) {
	computer := newComputer(t, "http_port "+freePort(t)+"\nwebrtc_port "+freePort(t))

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

func TestStatusSaysWhenStopped(t *testing.T) {
	computer := newComputer(t, "")

	if got := computer.run(t, "status"); got != "neko is not running.\n" {
		t.Errorf("got %q", got)
	}
}

func TestDoctorFindsUsedPort(t *testing.T) {
	// The fake health check already listens on the configured http_port.
	computer := newComputer(t, "")

	output, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed with a port in use")
	}

	expectContains(t, output, "http_port: ", "address already in use")
}

func TestDoctorChecksServePort(t *testing.T) {
	computer := newComputer(t, "http_port "+freePort(t)+"\ntailscale on\nwebrtc_port "+freePort(t))
	computer.connectTailnet(t)
	computer.setPreferences(t, currentUser(t), 0)
	expectContains(t, computer.run(t, "doctor"), "Tailscale  ok")

	computer.write(t, filepath.Join(computer.state, "serve"), otherServe)

	output, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed with the port of another service")
	}

	expectContains(t, output, "choose another https_port")
}

func TestDoctorShowsMistakeInConfig(t *testing.T) {
	computer := newComputer(t, "colour red")

	output, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed with a broken neko.conf")
	}

	expectContains(t, output, "colour: unknown option")
}

func TestDoctorChecksOperatorAndFirewall(t *testing.T) {
	computer := newComputer(t, "http_port "+freePort(t)+"\nwebrtc_port "+freePort(t))
	computer.connectTailnet(t)
	computer.write(t, computer.program.firewallFile, "ENABLED=yes\n")

	const rule = "pkexec ufw allow in on tailscale0"

	computer.setPreferences(t, currentUser(t), 0)
	expectContains(t, computer.run(t, "doctor"), "Tailscale  ok", rule)

	computer.setPreferences(t, currentUser(t), netfilterOn)
	expectMissing(t, computer.run(t, "doctor"), rule)

	computer.setPreferences(t, currentUser(t), 0)
	computer.write(t, computer.program.firewallFile, "ENABLED=no\n")
	expectMissing(t, computer.run(t, "doctor"), rule)
}

func TestDoctorFindsUsedVideoPort(t *testing.T) {
	var listen net.ListenConfig

	connection, err := listen.ListenPacket(t.Context(), "udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()

	_, port, err := net.SplitHostPort(connection.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}

	computer := newComputer(t, "http_port "+freePort(t)+"\nwebrtc_port "+port)

	output, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed with a port in use")
	}

	expectContains(t, output, "webrtc_port: ")
}

func TestDoctorAcceptsRunningRoom(t *testing.T) {
	computer := newComputer(t, "tailscale on")
	computer.connectTailnet(t)
	computer.setPreferences(t, currentUser(t), 0)
	computer.run(t, "up")

	// The room itself uses http_port here.
	expectContains(t, computer.run(t, "doctor"), "Ports      ok")

	// The page of the room still leads to the old port.
	computer.configure(t, "tailscale on\nhttp_port "+freePort(t))
	expectContains(t, computer.run(t, "doctor"), "Tailscale  ok", "Ports      ok")
}

func TestDoctorFindsReadableIncludedPasswords(t *testing.T) {
	computer := newComputer(t, "http_port "+freePort(t)+"\ninclude local.conf")
	included := filepath.Join(filepath.Dir(computer.program.directories.configFile()), "local.conf")
	computer.write(t, included, "user_password secret-other\n")

	err := os.Chmod(included, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	output, err := computer.try(t, "doctor")
	if err == nil {
		t.Error("doctor passed with public passwords")
	}

	expectContains(t, output, "run chmod 600 "+included)
}

func (computer *fakeComputer) setPreferences(t *testing.T, operator string, netfilterMode int) {
	t.Helper()
	computer.write(t, filepath.Join(computer.state, "preferences"),
		fmt.Sprintf(`{"OperatorUser":%q,"NetfilterMode":%d}`, operator, netfilterMode))
}

func currentUser(t *testing.T) string {
	t.Helper()

	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}

	return current.Username
}
