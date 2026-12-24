package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"syscall"
)

const usage = `usage: neko <command>

  up [--image name]   start the browser, or apply a changed neko.conf
  down                stop it and stop serving it on the tailnet
  logs [-f]           show its logs
  update              download the newest image
  status              show the address, the image and every automatic choice
  doctor              check this computer and show how to fix each problem
  config              show the final configuration and the Podman command
  reset [image]       delete the saved browser profile
`

const exitUsage = 2

var errUsage = errors.New("invalid arguments; see neko help")

type program struct {
	stdin             io.Reader
	stdout            io.Writer
	stderr            io.Writer
	directories       directories
	deviceDirectories []string
	firewallFile      string
	architecture      string
	registryURL       string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	err := run(ctx, os.Args[1:])

	stop()

	if errors.Is(err, errUsage) {
		_, _ = fmt.Fprintln(os.Stderr, "neko:", err)

		os.Exit(exitUsage)
	}

	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "neko:", err)

		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	found, err := findDirectories()
	if err != nil {
		return err
	}

	neko := &program{
		stdin:             os.Stdin,
		stdout:            os.Stdout,
		stderr:            os.Stderr,
		directories:       found,
		deviceDirectories: []string{"/etc/cdi", "/var/run/cdi"},
		firewallFile:      "/etc/ufw/ufw.conf",
		architecture:      runtime.GOARCH,
		registryURL:       "https://" + registryHost,
	}

	return neko.run(ctx, args)
}

func (program *program) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		args = []string{"help"}
	}

	command, rest := args[0], args[1:]

	if slices.Contains([]string{"up", "down", "update", "reset"}, command) {
		lock, err := program.directories.lock()
		if err != nil {
			return err
		}
		defer lock.Close()
	}

	switch command {
	case "up":
		return program.up(ctx, rest)
	case "logs":
		return program.logs(ctx, rest)
	case "reset":
		return program.reset(ctx, rest)
	default:
		if len(rest) > 0 {
			return errUsage
		}

		return program.runWithoutArguments(ctx, command)
	}
}

func (program *program) runWithoutArguments(ctx context.Context, command string) error {
	switch command {
	case "down":
		return program.down(ctx)
	case "update":
		return program.update(ctx)
	case "status":
		return program.status(ctx)
	case "doctor":
		return program.doctor(ctx)
	case "config":
		return program.showConfig(ctx)
	case "help", "-h", "--help":
		program.printf(usage)

		return nil
	default:
		return errUsage
	}
}

func (program *program) printf(format string, values ...any) {
	_, _ = fmt.Fprintf(program.stdout, format, values...)
}

func parseFlags(flags *flag.FlagSet, args []string) ([]string, error) {
	flags.SetOutput(io.Discard)

	err := flags.Parse(args)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUsage, err)
	}

	return flags.Args(), nil
}
