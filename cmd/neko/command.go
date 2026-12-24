package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

var (
	errNoAnswer     = errors.New("no answer in time")
	errNotInstalled = errors.New("not installed")
)

func commandOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	var stderr bytes.Buffer

	command := exec.CommandContext(ctx, name, args...)
	command.Stderr = &stderr

	output, err := command.Output()
	if err != nil {
		message := stderr.String()

		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// What it was waiting for may be on either output.
			err = errNoAnswer
			message += string(output)
		}

		return output, describeFailure(err, name, args[0], message)
	}

	return output, nil
}

func streamCommand(ctx context.Context, stdout, stderr io.Writer, name string, args ...string) error {
	command := exec.CommandContext(ctx, name, args...)
	command.Stdout = stdout
	command.Stderr = stderr

	err := command.Run()
	if err != nil {
		return describeFailure(err, name, args[0], "")
	}

	return nil
}

func describeFailure(err error, name, subcommand, stderr string) error {
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: %s", errNotInstalled, name)
	}

	message := strings.TrimSpace(stderr)
	if message != "" {
		return fmt.Errorf("%s %s: %s: %w", name, subcommand, message, err)
	}

	return fmt.Errorf("%s %s: %w", name, subcommand, err)
}
