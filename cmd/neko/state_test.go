package main

import (
	"errors"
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

	computer.expectNotServed(t)

	if state := computer.read(t, filepath.Join(computer.state, "container")); state != "" {
		t.Errorf("the container is still %s", state)
	}

	_, err := os.Stat(computer.program.directories.state)
	if !os.IsNotExist(err) {
		t.Errorf("the state is still there: %v", err)
	}
}

func TestDamagedStateNamesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")

	err := os.WriteFile(path, []byte("{"), privateFile)
	if err != nil {
		t.Fatal(err)
	}

	_, err = readState(path)
	if !errors.Is(err, errDamagedState) {
		t.Fatalf("got error %v", err)
	}

	expectContains(t, err.Error(), path)
}

func TestDownRecoversWithoutState(t *testing.T) {
	tests := map[string]func(t *testing.T, path string){
		"missing": func(t *testing.T, path string) {
			t.Helper()

			err := os.Remove(path)
			if err != nil {
				t.Fatal(err)
			}
		},
		"empty": func(t *testing.T, path string) {
			t.Helper()

			err := os.WriteFile(path, nil, privateFile)
			if err != nil {
				t.Fatal(err)
			}
		},
	}

	for name, damage := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "")
			computer.connectTailnet(t)
			computer.run(t, "up")
			damage(t, computer.program.directories.stateFile())

			_, err := computer.try(t, "status")
			if err == nil {
				t.Error("status made up a state")
			}

			t.Setenv("FAKE_SERVE_DENIED", "1")

			_, err = computer.try(t, "down")
			if err == nil {
				t.Error("did not say that the address is still served")
			}

			t.Setenv("FAKE_SERVE_DENIED", "")
			computer.run(t, "down")
			computer.expectNotServed(t)
		})
	}
}

func TestDownWithoutRoomTouchesNothing(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)
	computer.run(t, "down")

	if got := computer.calls(t, "tailscale"); len(got) != 0 {
		t.Errorf("called Tailscale without a room: %q", got)
	}
}

func TestStateIsPrivate(t *testing.T) {
	computer := newComputer(t, "persist yes")
	computer.run(t, "up")

	directories := computer.program.directories
	expectMode(t, directories.state, 0o700)
	expectMode(t, directories.stateFile(), 0o600)
	expectMode(t, directories.settings(), 0o600)
	expectMode(t, directories.profile(application{name: "firefox"}), 0o700)
}

func TestSecondCommandWaitsItsTurn(t *testing.T) {
	computer := newComputer(t, "")

	lock, err := computer.program.directories.lock()
	if err != nil {
		t.Fatal(err)
	}

	for _, command := range []string{"up", "down", "update", "reset"} {
		_, err = computer.try(t, command)
		if !errors.Is(err, errLocked) {
			t.Errorf("neko %s: got error %v", command, err)
		}
	}

	computer.run(t, "status")

	err = lock.Close()
	if err != nil {
		t.Fatal(err)
	}

	computer.run(t, "up")
}
