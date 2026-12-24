package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	bold   = "\x1b[1m"
	red    = "\x1b[1;31m"
	green  = "\x1b[1;32m"
	yellow = "\x1b[1;33m"
	blue   = "\x1b[1;34m"
	reset  = "\x1b[0m"

	mebibyte         = 1 << 20
	progressInterval = 100 * time.Millisecond
	defaultWidth     = 80
	narrowestBar     = 10
	percent          = 100
)

var errNoTerminal = errors.New("grab asks before it changes something; without a terminal, use --yes")

func isTerminal(file *os.File) bool {
	_, err := unix.IoctlGetTermios(int(file.Fd()), unix.TCGETS)

	return err == nil
}

func (program *program) paint(color, text string) string {
	if !program.hasColor {
		return text
	}

	return color + text + reset
}

func (program *program) stepf(format string, values ...any) {
	_, _ = fmt.Fprintln(program.stdout, program.paint(blue, "::"), program.paint(bold, fmt.Sprintf(format, values...)))
}

func (program *program) warnf(format string, values ...any) {
	_, _ = fmt.Fprintln(program.stderr, program.paint(yellow, "warning:"), fmt.Sprintf(format, values...))
}

func (program *program) printError(err error) {
	_, _ = fmt.Fprintln(program.stderr, program.paint(red, "error:"), err)
}

func (program *program) confirm(question string) (bool, error) {
	prompt := program.paint(blue, "::") + " " + program.paint(bold, question+" [Y/n]") + " "

	if program.isYes {
		_, _ = fmt.Fprintln(program.stdout, prompt)

		return true, nil
	}

	_, _ = fmt.Fprint(program.stdout, prompt)

	answer, err := bufio.NewReader(program.stdin).ReadString('\n')
	if errors.Is(err, io.EOF) {
		_, _ = fmt.Fprintln(program.stdout)

		return false, errNoTerminal
	}

	if err != nil {
		return false, err
	}

	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "", "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

func mebibytes(size int64) string {
	return fmt.Sprintf("%.2f MiB", float64(size)/mebibyte)
}

// progress draws one line for each download, like pacman.
type progress struct {
	program *program
	lines   []*progressLine
	started time.Time
	done    chan struct{}
	group   sync.WaitGroup
}

type progressLine struct {
	name       string
	totalBytes int64
	doneBytes  atomic.Int64
	ended      atomic.Int64
}

func (line *progressLine) Write(data []byte) (int, error) {
	if line.doneBytes.Add(int64(len(data))) >= line.totalBytes {
		line.ended.CompareAndSwap(0, time.Now().UnixNano())
	}

	return len(data), nil
}

func (program *program) startProgress(plans []*plan) *progress {
	bars := &progress{program: program, started: time.Now(), done: make(chan struct{})}

	for _, planned := range plans {
		name := planned.repository.name + "-" + planned.release.Version
		bars.lines = append(bars.lines, &progressLine{name: name, totalBytes: planned.asset.SizeBytes})

		if !program.isInteractive {
			_, _ = fmt.Fprintf(program.stdout, " %s downloading...\n", name)
		}
	}

	if program.isInteractive {
		bars.draw()
		bars.group.Go(bars.run)
	}

	return bars
}

func (bars *progress) run() {
	ticker := time.NewTicker(progressInterval)
	defer ticker.Stop()

	for {
		select {
		case <-bars.done:
			bars.redraw()

			return
		case <-ticker.C:
			bars.redraw()
		}
	}
}

func (bars *progress) stop() {
	close(bars.done)
	bars.group.Wait()
}

func (bars *progress) redraw() {
	_, _ = fmt.Fprintf(bars.program.stdout, "\x1b[%dA", len(bars.lines))

	bars.draw()
}

func (bars *progress) draw() {
	width := terminalWidth()

	for _, line := range bars.lines {
		_, _ = fmt.Fprintf(bars.program.stdout, "\r\x1b[K%s\n", line.render(time.Since(bars.started), bars.started, width))
	}
}

func terminalWidth() int {
	size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || size.Col == 0 {
		return defaultWidth
	}

	return int(size.Col)
}

// render gives 60% of the width to the name and the numbers, and the rest to the bar.
func (line *progressLine) render(elapsed time.Duration, started time.Time, width int) string {
	const (
		numbersWidth = 34
		textPercent  = 60
		edges        = 8
		longestTime  = 99 * time.Minute
	)

	if ended := line.ended.Load(); ended > 0 {
		elapsed = time.Unix(0, ended).Sub(started)
	}

	done := line.doneBytes.Load()
	speed := float64(done) / max(elapsed.Seconds(), progressInterval.Seconds())

	remaining := elapsed
	if done < line.totalBytes && speed > 0 {
		remaining = time.Duration(float64(line.totalBytes-done) / speed * float64(time.Second))
	}

	nameWidth := max(width*textPercent/percent-numbersWidth, narrowestBar)
	name := line.name

	if len(name) > nameWidth {
		name = name[:nameWidth-3] + "..."
	}

	remaining = min(remaining, longestTime)
	minutes := int(remaining.Minutes())
	seconds := int((remaining - time.Duration(minutes)*time.Minute).Seconds())
	share := int(done * percent / max(line.totalBytes, 1))
	text := fmt.Sprintf(" %-*s %11s %7.1f MiB/s %02d:%02d", nameWidth, name,
		mebibytes(line.totalBytes), speed/mebibyte, minutes, seconds)

	barWidth := width - len(text) - edges
	if barWidth < narrowestBar {
		return fmt.Sprintf(" %-*s %3d%%", nameWidth, name, share)
	}

	filled := barWidth * share / percent

	return fmt.Sprintf("%s [%s%s] %3d%%", text, strings.Repeat("#", filled), strings.Repeat("-", barWidth-filled), share)
}
