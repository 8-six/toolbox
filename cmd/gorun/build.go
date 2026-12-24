package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	unusedLimit = 30 * 24 * time.Hour
	buildLimit  = 24 * time.Hour
	buildPrefix = "build-"

	cacheMode  = 0o700
	sourceMode = 0o600
)

type builder struct {
	goTool string
	cache  string
}

func newBuilder() (*builder, error) {
	goTool, err := exec.LookPath("go")
	if err != nil {
		return nil, fmt.Errorf("install Go or add it to PATH: %w", err)
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}

	return &builder{
		goTool: goTool,
		cache:  filepath.Join(cache, "gorun"),
	}, nil
}

func (builder *builder) binary(script *script, now time.Time) (string, error) {
	key, err := builder.key(script)
	if err != nil {
		return "", err
	}

	binary := filepath.Join(builder.cache, key)

	// The modification time records the last use, because noatime mounts keep no access time.
	err = os.Chtimes(binary, now, now)
	if err == nil {
		return binary, nil
	}

	err = builder.build(script, binary)
	if err != nil {
		return "", err
	}

	builder.clean(now)

	return binary, nil
}

// key covers everything that changes a build, so an edited, moved or restored script never runs an old one.
func (builder *builder) key(script *script) (string, error) {
	goTool, err := filepath.EvalSymlinks(builder.goTool)
	if err != nil {
		return "", err
	}

	details, err := os.Stat(goTool)
	if err != nil {
		return "", err
	}

	identity := fmt.Sprintf("%q\n", []string{
		script.path,
		goTool,
		details.ModTime().UTC().String(),
		runtime.GOOS,
		runtime.GOARCH,
		os.Getenv("GOEXPERIMENT"),
		os.Getenv("GOFLAGS"),
		os.Getenv("GOTOOLCHAIN"),
	})
	sum := sha256.Sum256(slices.Concat([]byte(identity), script.content))

	return hex.EncodeToString(sum[:]), nil
}

func (builder *builder) build(script *script, binary string) error {
	err := os.MkdirAll(builder.cache, cacheMode)
	if err != nil {
		return err
	}

	directory, err := os.MkdirTemp(builder.cache, buildPrefix)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(directory) }()

	err = builder.writeSources(script, directory)
	if err != nil {
		return err
	}

	args := []string{"build", "-trimpath", "-o", "script"}

	// Without an embedded go.sum, go has to create one.
	if script.module != "" && script.checksums == "" {
		args = append(args, "-mod=mod")
	}

	// Standard output belongs to the script.
	command := builder.command(script, directory, append(args, "main.go")...)
	command.Stdout = os.Stderr
	command.Stderr = os.Stderr

	err = command.Run()
	if err != nil {
		return fmt.Errorf("compile %s: %w", script.path, err)
	}

	return os.Rename(filepath.Join(directory, "script"), binary)
}

func (builder *builder) writeSources(script *script, directory string) error {
	// The line directive makes compiler errors and panics name the script.
	source := fmt.Appendf(nil, "//line %s:1\n%s", script.path, script.content)

	err := os.WriteFile(filepath.Join(directory, "main.go"), source, sourceMode)
	if err != nil {
		return err
	}

	if script.checksums != "" {
		err = os.WriteFile(filepath.Join(directory, "go.sum"), []byte(script.checksums), sourceMode)
		if err != nil {
			return err
		}
	}

	if script.module != "" {
		return os.WriteFile(filepath.Join(directory, "go.mod"), []byte(script.module), sourceMode)
	}

	output, err := builder.command(script, directory, "mod", "init", "script").CombinedOutput()
	if err != nil {
		return fmt.Errorf("go mod init: %w\n%s", err, output)
	}

	return nil
}

func (builder *builder) command(script *script, directory string, args ...string) *exec.Cmd {
	defaults := []string{"CGO_ENABLED=0"}
	required := []string{
		"GOOS=" + runtime.GOOS,
		"GOARCH=" + runtime.GOARCH,
		"GOWORK=off",
		"PWD=" + directory,
	}

	command := exec.Command(builder.goTool, args...) //nolint:noctx // Ctrl+C reaches go through the process group.
	command.Dir = directory
	command.Env = slices.Concat(os.Environ(), defaults, script.environment, required)

	return command
}

// clean ignores errors, because the next build tries again.
func (builder *builder) clean(now time.Time) {
	entries, err := os.ReadDir(builder.cache)
	if err != nil {
		return
	}

	for _, entry := range entries {
		details, err := entry.Info()
		if err != nil {
			continue
		}

		limit := unusedLimit

		if strings.HasPrefix(entry.Name(), buildPrefix) {
			limit = buildLimit
		}

		age := now.Sub(details.ModTime())

		if age > limit {
			_ = os.RemoveAll(filepath.Join(builder.cache, entry.Name()))
		}
	}
}
