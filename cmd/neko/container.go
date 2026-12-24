package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	readyTimeout  = time.Minute
	readyInterval = 250 * time.Millisecond
)

var (
	errNoImage  = errors.New("image not downloaded")
	errNotReady = errors.New("neko did not answer in time; see neko logs")
	errRootful  = errors.New("neko needs rootless Podman; run it as your own user, without sudo")
	errStopped  = errors.New("neko stopped while starting; see neko logs")
)

func checkRootless(ctx context.Context) error {
	output, err := commandOutput(ctx, "podman", "info", "--format={{.Host.Security.Rootless}}")
	if err != nil {
		return err
	}

	if strings.TrimSpace(string(output)) != "true" {
		return errRootful
	}

	return nil
}

// containerState is empty when there is no container. The label keeps `down` and `up` away from
// a container that someone else named neko.
func containerState(ctx context.Context) (string, error) {
	output, err := commandOutput(ctx, "podman", "ps", "--all", "--format={{.State}}",
		"--filter=name=^"+containerName+"$", "--filter=label="+containerLabel)

	return strings.TrimSpace(string(output)), err
}

func isRunning(ctx context.Context) (bool, error) {
	state, err := containerState(ctx)

	return state == "running", err
}

func removeContainer(ctx context.Context) error {
	state, err := containerState(ctx)
	if err != nil || state == "" {
		return err
	}

	// Stopping first gives the browser time to save its profile.
	_, err = commandOutput(ctx, "podman", "stop", "--time=10", containerName)
	if err != nil {
		return err
	}

	_, err = commandOutput(ctx, "podman", "rm", containerName)

	return err
}

func waitUntilReady(ctx context.Context, port int) error {
	ctx, cancel := context.WithTimeoutCause(ctx, readyTimeout, errNotReady)
	defer cancel()

	ticker := time.NewTicker(readyInterval)
	defer ticker.Stop()

	for !isHealthy(ctx, port) {
		running, err := isRunning(ctx)
		if err == nil && !running {
			return errStopped
		}

		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-ticker.C:
		}
	}

	return nil
}

func isHealthy(ctx context.Context, port int) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"http://"+loopback+":"+strconv.Itoa(port)+"/health", http.NoBody)
	if err != nil {
		return false
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()

	return response.StatusCode == http.StatusOK
}

type localImage struct {
	ID          string `json:"Id"`
	Created     time.Time
	RepoDigests []string
	Labels      map[string]string
}

func (image *localImage) describe() string {
	return fmt.Sprintf("%s, released %s",
		image.Labels["org.opencontainers.image.version"], image.Created.Format(time.DateOnly))
}

func inspectImage(ctx context.Context, name string) (localImage, error) {
	_, err := commandOutput(ctx, "podman", "image", "exists", name)
	if err != nil {
		return localImage{}, fmt.Errorf("%w: %s", errNoImage, name)
	}

	output, err := commandOutput(ctx, "podman", "image", "inspect", name)
	if err != nil {
		return localImage{}, err
	}

	var images []localImage

	err = json.Unmarshal(output, &images)
	if err != nil {
		return localImage{}, fmt.Errorf("parse podman image inspect: %w", err)
	}

	if len(images) == 0 {
		return localImage{}, fmt.Errorf("%w: %s", errNoImage, name)
	}

	return images[0], nil
}

func readImageFile(ctx context.Context, image, path string) ([]byte, error) {
	return commandOutput(ctx, "podman", "run", "--rm", "--pull=never", "--network=none", "--entrypoint=cat", image, path)
}

// Chromium leaves these behind when it is killed, and then refuses to open the profile.
func removeProfileLocks(profile string) error {
	for _, name := range []string{"SingletonCookie", "SingletonLock", "SingletonSocket"} {
		err := os.Remove(filepath.Join(profile, name))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	return nil
}
