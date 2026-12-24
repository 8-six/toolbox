package main

import (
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
			expectContains(t, pipelineFor(screen), want)
		})
	}
}
