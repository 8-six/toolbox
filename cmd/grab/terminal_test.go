package main

import (
	"strings"
	"testing"
	"time"
)

func TestProgressFitsTheTerminal(t *testing.T) {
	line := &progressLine{name: "helium-linux-0.23.4.1-with-a-long-name", totalBytes: 100 * mebibyte}
	line.doneBytes.Store(50 * mebibyte)

	for _, width := range []int{40, 80, 100, 200} {
		text := line.render(5*time.Second, time.Now(), width)
		if len(text) > width || !strings.HasSuffix(text, " 50%") {
			t.Errorf("%d columns: %q has %d", width, text, len(text))
		}
	}

	expectText(t, line.render(5*time.Second, time.Now(), 100), "100.00 MiB", "10.0 MiB/s 00:05", "[###", "--]")
}

func TestProgressOfAnEmptyFile(t *testing.T) {
	line := &progressLine{name: "empty"}
	expectText(t, line.render(0, time.Now(), 80), "00:00")
}

func TestTerminalShowsColorsAndProgress(t *testing.T) {
	computer := newComputer(t)
	computer.program.isInteractive = true
	computer.program.hasColor = true
	computer.publishTool(t, "1.0")
	expectText(t, computer.run(t, "install", "--yes", toolProject), blue+"::"+reset, "\x1b[1A", "100%")
}
