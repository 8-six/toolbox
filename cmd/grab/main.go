package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

var errOneProject = errors.New("--asset and --command need a single project")

type program struct {
	stdin         io.Reader
	stdout        io.Writer
	stderr        io.Writer
	directories   directories
	architecture  string
	apiURL        string
	token         string
	isInteractive bool
	hasColor      bool
	isYes         bool
	isJSON        bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, unix.SIGTERM)

	isInteractive := isTerminal(os.Stdout)
	grab := &program{
		stdin:         os.Stdin,
		stdout:        os.Stdout,
		stderr:        os.Stderr,
		architecture:  runtime.GOARCH,
		apiURL:        "https://api.github.com",
		isInteractive: isInteractive,
		hasColor:      isInteractive && isTerminal(os.Stderr) && os.Getenv("NO_COLOR") == "",
	}

	found, err := findDirectories()
	if err == nil {
		grab.directories = found
		err = grab.run(ctx, os.Args[1:])
	}

	stop()

	if err != nil {
		grab.printError(err)

		os.Exit(1)
	}
}

func (program *program) run(ctx context.Context, args []string) error {
	root := &cobra.Command{
		Use:           "grab",
		Short:         "Installs programs from GitHub releases",
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	root.SetArgs(args)
	root.SetIn(program.stdin)
	root.SetOut(program.stdout)
	root.SetErr(program.stderr)
	root.AddCommand(
		program.installCommand(),
		program.removeCommand(),
		program.upgradeCommand(),
		program.outdatedCommand(),
		program.listCommand(),
		program.infoCommand(),
		program.rollbackCommand(),
		program.pinCommand(),
	)

	return root.ExecuteContext(ctx)
}

// signIn runs only for the commands that use the network, because gh takes a moment to answer.
func (program *program) signIn(command *cobra.Command, _ []string) {
	program.token = githubToken(command.Context())
}

func (program *program) addYes(command *cobra.Command) {
	command.Flags().BoolVarP(&program.isYes, "yes", "y", false, "do not ask")
}

func (program *program) addJSON(command *cobra.Command) {
	command.Flags().BoolVar(&program.isJSON, "json", false, "print JSON")
}

func (program *program) installCommand() *cobra.Command {
	var options installOptions

	command := &cobra.Command{
		Use:     "install <owner/name>[@version]...",
		Aliases: []string{"i", "add"},
		Short:   "Install the latest release of a project, or the version after the @",
		Example: "  grab install BurntSushi/ripgrep\n  grab install https://github.com/neovim/neovim@v0.11.0",
		Args:    cobra.MinimumNArgs(1),
		PreRun:  program.signIn,
		RunE: func(command *cobra.Command, args []string) error {
			if len(args) > 1 && (options.assetPattern != "" || len(options.commands) > 0) {
				return errOneProject
			}

			return program.install(command.Context(), args, options)
		},
		ValidArgsFunction: cobra.NoFileCompletions,
	}

	command.Flags().StringVar(&options.assetPattern, "asset", "",
		`choose the file of the release, such as "*musl*"; upgrades keep the choice`)
	command.Flags().StringSliceVar(&options.commands, "command", nil,
		"choose the programs of the file that become commands; upgrades keep the choice")
	command.Flags().BoolVar(&options.skipsAttestation, "skip-attestation", false,
		"do not check who built the file; upgrades keep the choice")
	program.addYes(command)

	for _, name := range []string{"asset", "command"} {
		// It fails only for a flag that does not exist.
		_ = command.RegisterFlagCompletionFunc(name, cobra.NoFileCompletions)
	}

	return command
}

func (program *program) removeCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "remove <name>...",
		Aliases: []string{"rm", "uninstall"},
		Short:   "Remove projects, but not the settings that their programs saved",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			return program.remove(command.Context(), args)
		},
		ValidArgsFunction: program.completeInstalled,
	}

	program.addYes(command)

	return command
}

func (program *program) upgradeCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "upgrade [name]...",
		Aliases: []string{"up", "update"},
		Short:   "Upgrade projects, or all of them",
		PreRun:  program.signIn,
		RunE: func(command *cobra.Command, args []string) error {
			return program.upgrade(command.Context(), args)
		},
		ValidArgsFunction: program.completeInstalled,
	}

	program.addYes(command)

	return command
}

func (program *program) outdatedCommand() *cobra.Command {
	command := &cobra.Command{
		Use:    "outdated",
		Short:  "List the projects that have a newer release",
		Args:   cobra.NoArgs,
		PreRun: program.signIn,
		RunE: func(command *cobra.Command, _ []string) error {
			return program.outdated(command.Context())
		},
	}

	program.addJSON(command)

	return command
}

func (program *program) listCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the installed projects",
		Args:    cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return program.list()
		},
	}

	program.addJSON(command)

	return command
}

func (program *program) infoCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "info <name>...",
		Short: "Show the version, the files and what was verified",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return program.info(args)
		},
		ValidArgsFunction: program.completeInstalled,
	}

	program.addJSON(command)

	return command
}

func (program *program) rollbackCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rollback <name>",
		Short: "Return to the version before the last upgrade, and pin it",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			return program.rollback(command.Context(), args[0])
		},
		ValidArgsFunction: program.completeInstalled,
	}
}

func (program *program) pinCommand() *cobra.Command {
	var isOff bool

	command := &cobra.Command{
		Use:   "pin <name>...",
		Short: "Keep projects at their version when you upgrade",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return program.pin(args, !isOff)
		},
		ValidArgsFunction: program.completeInstalled,
	}

	command.Flags().BoolVar(&isOff, "off", false, "let them upgrade again")

	return command
}

// completeInstalled reads only the disk, so that Tab never waits for the network.
func (program *program) completeInstalled(
	command *cobra.Command, args []string, typed string,
) ([]cobra.Completion, cobra.ShellCompDirective) {
	opened, err := openStore(program.directories.stateFile())
	if err != nil || len(args) > 0 && command.Name() == "rollback" {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var names []cobra.Completion

	for index := range opened.projects {
		project := &opened.projects[index]
		isTyped := slices.ContainsFunc(args, project.repository().matches)

		if !isTyped && strings.HasPrefix(strings.ToLower(project.Name), strings.ToLower(typed)) {
			names = append(names, cobra.CompletionWithDesc(project.Name, project.repository().String()+" "+project.Current.Tag))
		}
	}

	return names, cobra.ShellCompDirectiveNoFileComp
}
