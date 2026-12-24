package main

import (
	"os"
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
	computer := newComputer(t, "http_port 18080\ntailscale on")
	computer.connectTailnet(t)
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
