package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	expectContains(t, computer.run(t, "update"), "Run neko up to restart with the new image.")
}

func TestUpdateIncludesImageOfTheRoom(t *testing.T) {
	computer := newComputer(t, "image edge")
	computer.run(t, "up", "--image", "chrome")
	computer.run(t, "update")

	want := []string{
		"podman pull ghcr.io/m1k1o/neko/google-chrome:3",
		"podman pull ghcr.io/m1k1o/neko/microsoft-edge:3",
		"podman pull ghcr.io/m1k1o/neko/google-chrome:3",
	}
	if got := computer.calls(t, "podman pull"); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUpReplacesContainerThatStoppedOrIsOld(t *testing.T) {
	tests := map[string]func(t *testing.T, computer *fakeComputer){
		"after a reboot": func(t *testing.T, computer *fakeComputer) {
			t.Helper()
			computer.write(t, filepath.Join(computer.state, "container"), "exited\n")
		},
		"after an update": func(t *testing.T, computer *fakeComputer) {
			t.Helper()
			computer.write(t, filepath.Join(computer.state, "image"), `[{"Id":"newer"}]`)
		},
	}

	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "")
			computer.run(t, "up")
			change(t, computer)
			computer.run(t, "up")

			expectOrder(t, computer.allCalls(t),
				"podman run --detach", "podman stop --time=20 neko", "podman rm neko", "podman run --detach")
		})
	}
}

func TestLogsEndWithoutErrorOnInterrupt(t *testing.T) {
	computer := newComputer(t, "")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := computer.program.logs(ctx, true)
	if err != nil {
		t.Errorf("got error %v", err)
	}
}

func TestUpStartsFromProfileOfTheImage(t *testing.T) {
	computer := newComputer(t, "persist yes\nimage chrome")
	computer.installNvidia(t)

	profile := computer.program.directories.profile(application{name: "google-chrome"})

	t.Setenv("FAKE_COPY_STATUS", "1")

	_, err := computer.try(t, "up")
	if err == nil {
		t.Fatal("ignored a profile that was not copied")
	}

	t.Setenv("FAKE_COPY_STATUS", "0")
	computer.run(t, "up")
	computer.configure(t, "persist yes\nimage chrome\nguest_control yes")
	computer.run(t, "up")

	copies := computer.calls(t, "podman run --rm --pull=never --network=none --userns=keep-id:uid=1000,gid=1000"+
		" --user=1000:1000 --volume="+profile+":/profile --entrypoint=sh ghcr.io/m1k1o/neko/nvidia-google-chrome:3")
	if len(copies) != 2 || !strings.HasSuffix(copies[1], " sh /home/neko/.config/chromium") {
		t.Errorf("got copies %q, want the failed one and one more", copies)
	}
}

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
