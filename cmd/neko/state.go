package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

var (
	errDamagedState = errors.New("unreadable; run neko up to write it again")
	errNoState      = errors.New("neko is running, but its state is missing; run neko up to write it again")
)

// runningState records what `up` did, so that `down` undoes exactly that even if neko.conf changed.
type runningState struct {
	Fingerprint string       `json:"fingerprint"`
	Image       string       `json:"image"`
	ImageID     string       `json:"image_id"`
	UsesNvidia  bool         `json:"uses_nvidia"`
	URLs        []string     `json:"urls"`
	Notes       []string     `json:"notes"`
	Served      []servedPage `json:"served"`
}

func readState(path string) (runningState, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return runningState{}, err
	}

	var state runningState

	err = json.Unmarshal(content, &state)
	if err != nil || state.ImageID == "" && len(state.Served) == 0 {
		return runningState{}, fmt.Errorf("%s: %w", path, errDamagedState)
	}

	return state, nil
}

// previousState guesses the served page from neko.conf when a room left no readable state.
// Otherwise nothing would ever remove that page from the tailnet.
func (program *program) previousState(ctx context.Context) (runningState, error) {
	state, err := readState(program.directories.stateFile())
	if err == nil {
		return state, nil
	}

	if errors.Is(err, fs.ErrNotExist) {
		container, containerErr := containerState(ctx)
		if containerErr != nil || container == "" {
			return runningState{}, containerErr
		}
	} else if !errors.Is(err, errDamagedState) {
		return runningState{}, err
	}

	config, err := loadConfig(program.directories.configFile())
	if err != nil {
		return runningState{}, err
	}

	return runningState{Served: []servedPage{{Port: config.httpsPort, Target: config.serveTarget()}}}, nil
}

// write replaces the file in one step, so that an interrupted `up` leaves the old state or the new one.
func (state *runningState) write(path string) error {
	content, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	err = os.MkdirAll(filepath.Dir(path), privateDirectory)
	if err != nil {
		return err
	}

	temporary := path + ".new"

	err = os.WriteFile(temporary, content, privateFile)
	if err != nil {
		return err
	}

	return os.Rename(temporary, path)
}

var errLocked = errors.New("another neko command is running; wait for it to finish")

// lock keeps two commands from changing the same room. The system drops the lock when the process
// ends, so a killed command never leaves it behind.
func (directories directories) lock() (*os.File, error) {
	err := os.MkdirAll(directories.config, privateDirectory)
	if err != nil {
		return nil, err
	}

	directory, err := os.Open(directories.config)
	if err != nil {
		return nil, err
	}

	err = unix.Flock(int(directory.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		err = errLocked
	}

	if err != nil {
		return nil, errors.Join(fmt.Errorf("lock %s: %w", directories.config, err), directory.Close())
	}

	return directory, nil
}
