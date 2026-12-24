package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
