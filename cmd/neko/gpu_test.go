package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpUsesNvidia(t *testing.T) {
	computer := newComputer(t, "env NEKO_DESKTOP_SCREEN=1920x1080@60")
	computer.installNvidia(t)
	computer.run(t, "up")

	expectContains(t, computer.onlyStart(t), "--device=nvidia.com/gpu=all", "ghcr.io/m1k1o/neko/nvidia-firefox:3")
	expectContains(t, computer.read(t, computer.program.directories.settings()),
		`"codec":"h264"`, "framerate=60/1", "gop-size=60", "nvautogpuh264enc")
}

func TestUpWithoutNvidiaExplainsWhy(t *testing.T) {
	computer := newComputer(t, "image vivaldi")
	computer.installNvidia(t)

	output := computer.run(t, "up")

	expectContains(t, output, "GPU off: this image has no NVIDIA version: vivaldi.")
	expectMissing(t, computer.onlyStart(t), "nvidia")

	computer.configure(t, "image vivaldi\ngpu nvidia")

	_, err := computer.try(t, "up")
	if err == nil {
		t.Error("gpu nvidia started without an NVIDIA image")
	}
}

func TestPipelineFollowsFrameRateOfScreen(t *testing.T) {
	tests := map[string]string{
		"1920x1080@60": "framerate=60/1",
		"1920x1080":    "framerate=30/1",
		"":             "framerate=30/1",
		"1920x1080@x":  "framerate=30/1",
		"1920x1080@0":  "framerate=30/1",
	}

	for screen, want := range tests {
		t.Run(screen, func(t *testing.T) {
			expectContains(t, pipelineFor("nvh264enc", screen), want)
		})
	}
}

func TestUpChoosesEncoderByDriver(t *testing.T) {
	for driver, want := range map[string]string{
		"590.10\n":         "! nvautogpuh264enc name",
		"580.95.05\n":      "! nvh264enc name",
		"590.10\n590.10\n": "! nvautogpuh264enc name",
	} {
		t.Run(driver, func(t *testing.T) {
			computer := newComputer(t, "")
			computer.installNvidia(t)
			computer.write(t, filepath.Join(computer.state, "driver"), driver)
			computer.run(t, "up")
			expectContains(t, computer.read(t, computer.program.directories.settings()), want)
		})
	}
}

func TestUpFallsBackWithoutWorkingGPU(t *testing.T) {
	tests := map[string]struct {
		change func(t *testing.T, computer *fakeComputer)
		want   string
	}{
		"no driver": {
			change: func(t *testing.T, computer *fakeComputer) {
				t.Helper()

				err := os.Remove(filepath.Join(computer.state, "driver"))
				if err != nil {
					t.Fatal(err)
				}
			},
			want: "the NVIDIA driver does not answer",
		},
		"unknown driver": {
			change: func(t *testing.T, computer *fakeComputer) {
				t.Helper()
				computer.write(t, filepath.Join(computer.state, "driver"), "[N/A]")
			},
			want: "the NVIDIA driver does not answer",
		},
		"backup of the device file": {
			change: func(t *testing.T, computer *fakeComputer) {
				t.Helper()

				path := filepath.Join(computer.program.deviceDirectories[0], "nvidia.yaml")

				err := os.Rename(path, path+".bak")
				if err != nil {
					t.Fatal(err)
				}
			},
			want: "no NVIDIA device in Podman",
		},
		"another device": {
			change: func(t *testing.T, computer *fakeComputer) {
				t.Helper()
				computer.write(t, filepath.Join(computer.program.deviceDirectories[0], "nvidia.yaml"), "kind: other.com/gpu")
			},
			want: "no NVIDIA device in Podman",
		},
		"arm64": {
			change: func(_ *testing.T, computer *fakeComputer) { computer.program.architecture = "arm64" },
			want:   "this image has no NVIDIA version",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "")
			computer.installNvidia(t)
			test.change(t, computer)

			expectContains(t, computer.run(t, "up"), "GPU off: ", test.want)
			expectMissing(t, computer.onlyStart(t), "nvidia")
		})
	}
}
