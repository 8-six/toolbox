package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCommandOutputIncludesWhatTheProgramSaid(t *testing.T) {
	_, err := commandOutput(t.Context(), "sh", "-c", "echo the disk is full >&2; exit 3")
	if err == nil {
		t.Fatal("a failed program returned no error")
	}

	expectContains(t, err.Error(), "the disk is full", "exit status 3")
}

func TestStreamCommandKeepsOutputsApart(t *testing.T) {
	var stdout, stderr strings.Builder

	err := streamCommand(t.Context(), &stdout, &stderr, "sh", "-c", "echo result; echo progress >&2")
	if err != nil {
		t.Fatal(err)
	}

	if stdout.String() != "result\n" || stderr.String() != "progress\n" {
		t.Errorf("got stdout %q and stderr %q", stdout.String(), stderr.String())
	}
}

func TestMissingProgramIsNamed(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := commandOutput(t.Context(), "podman", "info")
	if err == nil || err.Error() != "not installed: podman" {
		t.Errorf("got error %v", err)
	}
}

func TestTimeoutShowsWhatTheProgramWaitedFor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	_, err := commandOutput(ctx, "sh", "-c", "echo To enable, visit https://example.com; exec sleep 10")
	if err == nil {
		t.Fatal("a program without an answer returned no error")
	}

	expectContains(t, err.Error(), "no answer in time", "visit https://example.com")
}
