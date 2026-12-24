package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// runningState records what `up` did, so that `down` undoes exactly that even if neko.conf changed.
type runningState struct {
	Fingerprint string   `json:"fingerprint"`
	Image       string   `json:"image"`
	UsesNvidia  bool     `json:"uses_nvidia"`
	URLs        []string `json:"urls"`
	Notes       []string `json:"notes"`
	ServePort   int      `json:"serve_port"`
	ServeTarget string   `json:"serve_target"`
}

func readState(path string) (runningState, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return runningState{}, nil
	}

	if err != nil {
		return runningState{}, err
	}

	var state runningState

	err = json.Unmarshal(content, &state)
	if err != nil {
		return runningState{}, fmt.Errorf("parse %s: %w", path, err)
	}

	return state, nil
}

func (state *runningState) write(path string) error {
	content, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return os.WriteFile(path, content, privateFile)
}
