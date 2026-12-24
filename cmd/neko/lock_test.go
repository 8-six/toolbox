package main

import (
	"errors"
	"testing"
)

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
