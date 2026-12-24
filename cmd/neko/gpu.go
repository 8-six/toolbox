package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	nvidiaDevice     = "nvidia.com/gpu"
	defaultFrameRate = 30

	// From https://neko.m1k1o.net/docs/v3/installation/examples#nvidia, with the frame rate of the screen.
	nvidiaPipeline = "ximagesrc display-name={display} show-pointer=true use-damage=false" +
		" ! video/x-raw,framerate=%[1]d/1" +
		" ! cudaupload ! cudaconvert ! queue" +
		" ! video/x-raw(memory:CUDAMemory),format=NV12" +
		" ! nvautogpuh264enc name=encoder preset=2 gop-size=%[1]d spatial-aq=true temporal-aq=true" +
		" bitrate=4096 vbv-buffer-size=4096 rc-mode=6" +
		" ! h264parse config-interval=-1" +
		" ! video/x-h264,stream-format=byte-stream" +
		" ! appsink name=appsink"
)

var (
	errNoNvidiaDevice = errors.New("no NVIDIA device in Podman; check nvidia-smi and nvidia-cdi-refresh.service")
	errNoNvidiaImage  = errors.New("this image has no NVIDIA version")
)

func checkNvidia(chosen application, specificationDirectories []string) error {
	if !chosen.hasNvidiaVersion {
		return fmt.Errorf("%w: %s", errNoNvidiaImage, chosen.name)
	}

	for _, directory := range specificationDirectories {
		paths, err := filepath.Glob(filepath.Join(directory, "*"))
		if err != nil {
			continue
		}

		for _, path := range paths {
			specification, err := os.ReadFile(path)
			if err == nil && bytes.Contains(specification, []byte(nvidiaDevice)) {
				return nil
			}
		}
	}

	return errNoNvidiaDevice
}

func pipelineFor(screen string) string {
	_, rate, _ := strings.Cut(screen, "@")

	frameRate, err := strconv.Atoi(rate)
	if err != nil || frameRate <= 0 {
		frameRate = defaultFrameRate
	}

	return fmt.Sprintf(nvidiaPipeline, frameRate)
}
