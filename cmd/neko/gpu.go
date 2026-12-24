package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	driverTimeout = 15 * time.Second

	nvidiaDevice     = "nvidia.com/gpu"
	defaultFrameRate = 30

	// Neko recommends nvautogpuh264enc from this driver on, and nvh264enc before it.
	automaticEncoderDriver = 590

	// From https://neko.m1k1o.net/docs/v3/installation/examples#nvidia, with the frame rate of the screen.
	nvidiaPipeline = "ximagesrc display-name={display} show-pointer=true use-damage=false" +
		" ! video/x-raw,framerate=%[1]d/1" +
		" ! cudaupload ! cudaconvert ! queue" +
		" ! video/x-raw(memory:CUDAMemory),format=NV12" +
		" ! %[2]s name=encoder preset=2 gop-size=%[1]d spatial-aq=true temporal-aq=true" +
		" bitrate=4096 vbv-buffer-size=4096 rc-mode=6" +
		" ! h264parse config-interval=-1" +
		" ! video/x-h264,stream-format=byte-stream" +
		" ! appsink name=appsink"
)

var (
	errNoNvidiaDevice = errors.New("no NVIDIA device in Podman; check nvidia-smi and nvidia-cdi-refresh.service")
	errNoNvidiaDriver = errors.New("the NVIDIA driver does not answer; check nvidia-smi")
	errNoNvidiaImage  = errors.New("this image has no NVIDIA version")
)

// findEncoder also proves that the GPU works. Neko starts without one, and fails only when someone
// opens the page.
func (program *program) findEncoder(ctx context.Context, chosen application) (string, error) {
	if !chosen.hasNvidiaVersion || program.architecture != architectureAmd64 {
		return "", fmt.Errorf("%w: %s", errNoNvidiaImage, chosen.name)
	}

	if !hasNvidiaDevice(program.deviceDirectories) {
		return "", errNoNvidiaDevice
	}

	ctx, cancel := context.WithTimeout(ctx, driverTimeout)
	defer cancel()

	output, err := commandOutput(ctx, "nvidia-smi", "--query-gpu=driver_version", "--format=csv,noheader")
	if err != nil {
		return "", fmt.Errorf("%w: %w", errNoNvidiaDriver, err)
	}

	major, _, _ := strings.Cut(string(output), ".")

	version, err := strconv.Atoi(major)
	if err != nil {
		return "", fmt.Errorf("%w: unknown version %q", errNoNvidiaDriver, output)
	}

	if version < automaticEncoderDriver {
		return "nvh264enc", nil
	}

	return "nvautogpuh264enc", nil
}

// hasNvidiaDevice reads the same files as Podman, which ignores other extensions.
func hasNvidiaDevice(directories []string) bool {
	for _, directory := range directories {
		for _, pattern := range []string{"*.json", "*.yaml"} {
			paths, _ := filepath.Glob(filepath.Join(directory, pattern)) // It fails only for a wrong pattern.

			for _, path := range paths {
				specification, err := os.ReadFile(path)
				if err == nil && bytes.Contains(specification, []byte(nvidiaDevice)) {
					return true
				}
			}
		}
	}

	return false
}

func pipelineFor(encoder, screen string) string {
	_, rate, _ := strings.Cut(screen, "@")

	frameRate, err := strconv.Atoi(rate)
	if err != nil || frameRate <= 0 {
		frameRate = defaultFrameRate
	}

	return fmt.Sprintf(nvidiaPipeline, frameRate, encoder)
}
