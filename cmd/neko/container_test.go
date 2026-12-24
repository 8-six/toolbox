package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestUpReportsContainerThatStops(t *testing.T) {
	computer := newComputer(t, "")
	computer.configure(t, "http_port "+freePort(t))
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

func TestOnlyStatusOKIsHealthy(t *testing.T) {
	for code, want := range map[int]bool{http.StatusOK: true, http.StatusBadGateway: false} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(code)
		}))
		t.Cleanup(server.Close)

		port, err := strconv.Atoi(server.URL[strings.LastIndex(server.URL, ":")+1:])
		if err != nil {
			t.Fatal(err)
		}

		if got := isHealthy(t.Context(), port); got != want {
			t.Errorf("got %t for status %d, want %t", got, code, want)
		}
	}
}

func TestDownClosesBrowserBeforeContainer(t *testing.T) {
	computer := newComputer(t, "image brave")
	computer.run(t, "up")
	computer.run(t, "down")

	expectOrder(t, computer.allCalls(t),
		"podman ps --all --format={{.State}} --filter=name=^neko$ --filter=label=toolbox=neko\n",
		"podman kill --signal=TERM neko\n",
		"podman exec neko pkill -TERM -o -x brave|vivaldi-bin\n",
		"podman stop --time=20 neko\n",
		"podman rm neko\n",
	)
}
