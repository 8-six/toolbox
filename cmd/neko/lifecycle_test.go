package main

import (
	"slices"
	"testing"
)

func TestUpRestartsOnlyWhenSomethingChanged(t *testing.T) {
	computer := newComputer(t, "")
	computer.run(t, "up")
	computer.run(t, "up")
	computer.onlyStart(t)

	computer.configure(t, "guest_control yes")
	computer.run(t, "up")

	if starts := computer.calls(t, "podman run --detach"); len(starts) != 2 {
		t.Errorf("got %d starts after a change, want 2", len(starts))
	}

	expectContains(t, computer.read(t, computer.program.directories.settings()), `"locked_controls":false`)
}

func TestUpDownloadsImageOnce(t *testing.T) {
	computer := newComputer(t, "")
	computer.run(t, "up")
	computer.run(t, "down")
	computer.run(t, "up")

	if pulls := computer.calls(t, "podman pull"); len(pulls) != 1 {
		t.Errorf("got %d downloads, want 1: %q", len(pulls), pulls)
	}
}

func TestUpImageReplacesConfiguredOneOnce(t *testing.T) {
	computer := newComputer(t, "image brave")
	computer.run(t, "up", "--image", "chrome")
	expectContains(t, computer.onlyStart(t), "ghcr.io/m1k1o/neko/google-chrome:3")

	computer.run(t, "up")

	starts := computer.calls(t, "podman run --detach")
	expectContains(t, starts[len(starts)-1], "ghcr.io/m1k1o/neko/brave:3")
}

func TestLogsFollowOnlyWhenAsked(t *testing.T) {
	computer := newComputer(t, "")

	expectContains(t, computer.run(t, "logs"), "webrtc starting")
	expectContains(t, computer.run(t, "logs", "-f"), "webrtc starting")

	want := []string{"podman logs --follow=false neko", "podman logs --follow=true neko"}
	if got := computer.calls(t, "podman logs"); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUpdateDownloadsConfiguredImage(t *testing.T) {
	computer := newComputer(t, "image edge")
	expectMissing(t, computer.run(t, "update"), "neko up")

	want := []string{"podman pull ghcr.io/m1k1o/neko/microsoft-edge:3"}
	if got := computer.calls(t, "podman pull"); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	computer.run(t, "up")
	expectContains(t, computer.run(t, "update"), "Run neko up to restart with this image.")
}
