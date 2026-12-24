package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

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

	err = syscall.Flock(int(directory.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		err = errLocked
	}

	if err != nil {
		return nil, errors.Join(fmt.Errorf("lock %s: %w", directories.config, err), directory.Close())
	}

	return directory, nil
}
