package main

import (
	"os"
	"path/filepath"
	"testing"
)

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

func TestDamagedStateNamesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")

	err := os.WriteFile(path, []byte("{"), privateFile)
	if err != nil {
		t.Fatal(err)
	}

	_, err = readState(path)
	if err == nil {
		t.Fatal("accepted a damaged file")
	}

	expectContains(t, err.Error(), path)
}
