package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

var errRunning = errors.New("neko is running; run neko down first")

func (program *program) reset(ctx context.Context, args []string) error {
	chosen, err := program.chooseApplication(args)
	if err != nil {
		return err
	}

	running, err := isRunning(ctx)
	if err != nil {
		return err
	}

	if running {
		return errRunning
	}

	profile := program.directories.profile(chosen)

	_, err = os.Stat(profile)
	if errors.Is(err, fs.ErrNotExist) {
		program.printf("%s has no saved profile.\n", chosen.name)

		return nil
	}

	if err != nil {
		return err
	}

	isConfirmed, err := program.confirm(fmt.Sprintf("Delete %s, with its logins and history?", profile))
	if err != nil || !isConfirmed {
		return err
	}

	return os.RemoveAll(profile)
}

func (program *program) chooseApplication(args []string) (application, error) {
	switch len(args) {
	case 0:
		config, err := loadConfig(program.directories.configFile())
		if err != nil {
			return application{}, err
		}

		return findApplication(config.image)
	case 1:
		return findApplication(args[0])
	default:
		return application{}, errUsage
	}
}

func (program *program) confirm(question string) (bool, error) {
	program.printf("%s [y/N] ", question)

	answer, err := bufio.NewReader(program.stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}

	return strings.EqualFold(strings.TrimSpace(answer), "y"), nil
}
