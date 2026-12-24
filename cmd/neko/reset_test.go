package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestResetWithoutProfileSaysSo(t *testing.T) {
	computer := newComputer(t, "image brave")
	expectContains(t, computer.run(t, "reset"), "brave has no saved profile.")

	_, err := computer.try(t, "reset", "netscape")
	if err == nil {
		t.Error("reset accepted an unknown image")
	}
}
