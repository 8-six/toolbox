package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
)

func (program *program) up(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("up", flag.ContinueOnError)
	image := flags.String("image", "", "")

	rest, err := parseFlags(flags, args)
	if err != nil {
		return err
	}

	if len(rest) > 0 {
		return errUsage
	}

	config, err := program.prepareConfig()
	if err != nil {
		return err
	}

	if *image != "" {
		config.image = *image
	}

	err = checkRootless(ctx)
	if err != nil {
		return err
	}

	plan, err := program.plan(ctx, config)
	if err != nil {
		return err
	}

	return program.start(ctx, &plan)
}

func (program *program) prepareConfig() (roomConfig, error) {
	path := program.directories.configFile()

	isCreated, err := createConfig(path)
	if err != nil {
		return roomConfig{}, err
	}

	if isCreated {
		program.printf("Created %s with new passwords. Run neko doctor to check Tailscale and the firewall.\n", path)
	}

	config, err := loadConfig(path)
	if err != nil {
		return roomConfig{}, err
	}

	return config, config.addMissingPasswords(path)
}

func (program *program) start(ctx context.Context, plan *roomPlan) error {
	previous, err := readState(plan.directories.stateFile())
	if err != nil {
		return err
	}

	image, err := program.ensureImage(ctx, plan.image())
	if err != nil {
		return err
	}

	err = plan.serve(ctx, previous.ServeTarget)
	if err != nil {
		return err
	}

	next, err := plan.writeFiles(ctx, image.ID)
	if err != nil {
		return err
	}

	err = plan.apply(ctx, previous, &next)
	if err != nil {
		return err
	}

	program.printRoom(next)

	return nil
}

func (plan *roomPlan) apply(ctx context.Context, previous runningState, next *runningState) error {
	running, err := isRunning(ctx)
	if err != nil {
		return err
	}

	needsContainer := !running || previous.Fingerprint != next.Fingerprint
	if needsContainer {
		err = removeContainer(ctx)
		if err != nil {
			return err
		}
	}

	err = next.releasePort(ctx, previous)
	if err != nil {
		return err
	}

	// Written before the container starts, so that `down` can clean up after a failed start.
	err = next.write(plan.directories.stateFile())
	if err != nil {
		return err
	}

	if !needsContainer {
		return nil
	}

	return plan.startContainer(ctx)
}

func (program *program) ensureImage(ctx context.Context, name string) (localImage, error) {
	image, err := inspectImage(ctx, name)
	if !errors.Is(err, errNoImage) {
		return image, err
	}

	err = program.pull(ctx, name)
	if err != nil {
		return localImage{}, err
	}

	return inspectImage(ctx, name)
}

func (program *program) pull(ctx context.Context, name string) error {
	return streamCommand(ctx, program.stderr, program.stderr, "podman", "pull", name)
}

func (program *program) printRoom(state runningState) {
	program.printf("%s\n", strings.Join(state.URLs, "\n"))
	program.printf("Passwords: %s\n", program.directories.configFile())

	for _, note := range state.Notes {
		program.printf("%s.\n", note)
	}
}

// serve falls back to this computer only when `tailscale auto` allows it. A port that belongs to
// something else is always an error, because the user has to choose another one.
func (plan *roomPlan) serve(ctx context.Context, previousTarget string) error {
	if !plan.isServed() {
		return nil
	}

	status, err := readServeStatus(ctx)
	if err == nil {
		err = status.checkPort(plan.config.httpsPort, plan.serveTarget(), previousTarget)
		if err != nil {
			return err
		}

		err = serve(ctx, plan.config.httpsPort, plan.serveTarget())
	}

	if err != nil && plan.config.tailscale == modeOn {
		return err
	}

	if err != nil {
		plan.node = tailnetNode{}
		plan.note("Only this computer can connect", err)
	}

	return nil
}

func (plan *roomPlan) writeFiles(ctx context.Context, imageID string) (runningState, error) {
	err := os.MkdirAll(plan.directories.state, privateDirectory)
	if err != nil {
		return runningState{}, err
	}

	settings, err := plan.settings()
	if err != nil {
		return runningState{}, err
	}

	err = os.WriteFile(plan.directories.settings(), settings, privateFile)
	if err != nil {
		return runningState{}, err
	}

	if plan.isPersisted {
		err = plan.writeProfile(ctx)
		if err != nil {
			return runningState{}, err
		}
	}

	return plan.nextState(imageID, settings), nil
}

func (plan *roomPlan) writeProfile(ctx context.Context) error {
	err := os.MkdirAll(plan.directories.profile(plan.application), privateDirectory)
	if err != nil {
		return err
	}

	original, err := readImageFile(ctx, plan.image(), plan.application.policy)
	if err != nil {
		return err
	}

	policies, err := persistentPolicies(original)
	if err != nil {
		return err
	}

	return os.WriteFile(plan.directories.policies(), policies, privateFile)
}

func (plan *roomPlan) nextState(imageID string, settings []byte) runningState {
	parts := slices.Concat([]string{imageID, string(settings)}, plan.containerArgs())
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))

	state := runningState{
		Fingerprint: hex.EncodeToString(sum[:]),
		Image:       plan.image(),
		UsesNvidia:  plan.usesNvidia,
		URLs:        plan.urls(),
		Notes:       plan.notes,
	}

	if plan.isServed() {
		state.ServePort = plan.config.httpsPort
		state.ServeTarget = plan.serveTarget()
	}

	return state
}

// releasePort frees the port of the previous `up` when this one does not serve it.
func (state *runningState) releasePort(ctx context.Context, previous runningState) error {
	if previous.ServePort == 0 || previous.ServePort == state.ServePort {
		return nil
	}

	err := stopServing(ctx, previous.ServePort, previous.ServeTarget)
	if err != nil && state.ServePort == 0 {
		// Tailscale may be off, so `down` tries again.
		state.ServePort, state.ServeTarget = previous.ServePort, previous.ServeTarget

		return nil
	}

	return err
}

func (plan *roomPlan) startContainer(ctx context.Context) error {
	if plan.isPersisted {
		err := removeProfileLocks(plan.directories.profile(plan.application))
		if err != nil {
			return err
		}
	}

	_, err := commandOutput(ctx, "podman", plan.containerArgs()...)
	if err != nil {
		return err
	}

	return waitUntilReady(ctx, plan.config.httpPort)
}

func (program *program) down(ctx context.Context) error {
	state, err := readState(program.directories.stateFile())
	if err != nil {
		return err
	}

	err = removeContainer(ctx)
	if err != nil {
		return err
	}

	if state.ServePort != 0 {
		err = stopServing(ctx, state.ServePort, state.ServeTarget)
		if err != nil {
			return err
		}
	}

	err = os.RemoveAll(program.directories.state)
	if err != nil {
		return err
	}

	program.printf("neko is stopped.\n")

	return nil
}

func (program *program) logs(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("logs", flag.ContinueOnError)
	follows := flags.Bool("f", false, "")

	rest, err := parseFlags(flags, args)
	if err != nil {
		return err
	}

	if len(rest) > 0 {
		return errUsage
	}

	err = streamCommand(ctx, program.stdout, program.stderr,
		"podman", "logs", fmt.Sprintf("--follow=%t", *follows), containerName)
	if ctx.Err() != nil {
		return nil //nolint:nilerr // Ctrl+C is how the user stops following the logs.
	}

	return err
}

func (program *program) update(ctx context.Context) error {
	config, err := loadConfig(program.directories.configFile())
	if err != nil {
		return err
	}

	plan, err := program.plan(ctx, config)
	if err != nil {
		return err
	}

	err = program.pull(ctx, plan.image())
	if err != nil {
		return err
	}

	running, err := isRunning(ctx)
	if err != nil {
		return err
	}

	if running {
		program.printf("Run neko up to restart with this image.\n")
	}

	return nil
}
