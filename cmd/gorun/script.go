package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

type script struct {
	path        string
	content     []byte
	module      string
	checksums   string
	environment []string
}

var (
	errDirectory   = errors.New("is a directory; use go run or go install for packages")
	errEnvironment = errors.New("go.env line is not NAME=VALUE")
	errNotComment  = errors.New("line inside a section does not start with //")
	errUnclosed    = errors.New("section has no closing line")
)

func loadScript(path string) (*script, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	content, err := os.ReadFile(path)
	if errors.Is(err, unix.EISDIR) {
		return nil, fmt.Errorf("%s: %w", path, errDirectory)
	}

	if err != nil {
		return nil, err
	}

	if bytes.HasPrefix(content, []byte("#!")) {
		copy(content, "//")
	}

	module, moduleErr := section(content, "go.mod")
	checksums, checksumsErr := section(content, "go.sum")
	variables, variablesErr := environment(content)

	err = errors.Join(moduleErr, checksumsErr, variablesErr)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return &script{
		path:        path,
		content:     content,
		module:      module,
		checksums:   checksums,
		environment: variables,
	}, nil
}

func environment(content []byte) ([]string, error) {
	text, err := section(content, "go.env")
	if err != nil {
		return nil, err
	}

	var variables []string

	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)

		if line == "" {
			continue
		}

		if !strings.Contains(line, "=") {
			return nil, fmt.Errorf("%w: %q", errEnvironment, line)
		}

		variables = append(variables, line)
	}

	return variables, nil
}

// section returns the text between the comments "NAME >>>" and "<<< NAME".
func section(content []byte, name string) (string, error) {
	opening := name + " >>>"
	closing := "<<< " + name

	var lines []string

	isInside := false

	for line := range strings.Lines(string(content)) {
		line = strings.TrimRight(line, "\r\n")
		text, isComment := strings.CutPrefix(line, "//")
		marker := strings.TrimSpace(text)

		switch {
		case !isInside:
			isInside = isComment && marker == opening

		case !isComment:
			return "", fmt.Errorf("%s: %w: %q", name, errNotComment, line)

		case marker == closing:
			return strings.Join(lines, ""), nil

		default:
			text = strings.TrimPrefix(text, " ")
			text = strings.TrimPrefix(text, ":")
			lines = append(lines, text+"\n")
		}
	}

	if isInside {
		return "", fmt.Errorf("%w: // %s", errUnclosed, closing)
	}

	return "", nil
}
