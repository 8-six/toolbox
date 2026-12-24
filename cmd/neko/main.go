package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, unix.SIGTERM)

	err := run(ctx, os.Args[1:])

	stop()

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
	root := &cobra.Command{
		Use:           "neko",
		Short:         "A shared browser in rootless Podman",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.SetDefaultShellCompDirective(cobra.ShellCompDirectiveNoFileComp)
	root.SetArgs(args)
	root.SetIn(program.stdin)
	root.SetOut(program.stdout)
	root.SetErr(program.stderr)

	root.AddCommand(
		program.upCommand(),
		program.logsCommand(),
		program.resetCommand(),
		simpleCommand("down", "Stop the browser, and stop serving it to the tailnet", program.locked(program.down)),
		simpleCommand("update", "Download the newest image, used by the next up", program.locked(program.update)),
		simpleCommand("status", "Show the address, the image, the GPU and whether there is an update", program.status),
		simpleCommand("doctor", "Check this computer and show how to fix each problem", program.doctor),
		simpleCommand("config", "Show the final options and the Podman command, without secrets", program.showConfig),
	)

	return root.ExecuteContext(ctx)
}

func simpleCommand(name, summary string, action func(context.Context) error) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: summary,
		Args:  cobra.NoArgs,
		RunE:  func(command *cobra.Command, _ []string) error { return action(command.Context()) },
	}
}

func (program *program) upCommand() *cobra.Command {
	var image string

	command := simpleCommand("up", "Start the browser, or apply a changed neko.conf",
		program.locked(func(ctx context.Context) error { return program.up(ctx, image) }))
	command.Flags().StringVar(&image, "image", "", "run this image instead, only this time")

	// It fails only for a flag that does not exist.
	_ = command.RegisterFlagCompletionFunc("image",
		cobra.FixedCompletions(imageNames(), cobra.ShellCompDirectiveNoFileComp))

	return command
}

func (program *program) logsCommand() *cobra.Command {
	var isFollowed bool

	command := simpleCommand("logs", "Show the logs of Neko",
		func(ctx context.Context) error { return program.logs(ctx, isFollowed) })
	command.Flags().BoolVarP(&isFollowed, "follow", "f", false, "keep showing new lines")

	return command
}

func (program *program) resetCommand() *cobra.Command {
	return &cobra.Command{
		Use:       "reset [image]",
		Short:     "Delete the saved browser profile, after asking",
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: imageNames(),
		RunE: func(command *cobra.Command, args []string) error {
			return program.locked(func(ctx context.Context) error {
				return program.reset(ctx, strings.Join(args, ""))
			})(command.Context())
		},
	}
}

func (program *program) locked(action func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		lock, err := program.directories.lock()
		if err != nil {
			return err
		}
		defer lock.Close()

		return action(ctx)
	}
}

func (program *program) printf(format string, values ...any) {
	_, _ = fmt.Fprintf(program.stdout, format, values...)
}
