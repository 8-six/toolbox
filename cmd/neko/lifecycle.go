package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
)

func (program *program) up(ctx context.Context, image string) error {
	config, err := program.prepareConfig()
	if err != nil {
		return err
	}

	if image != "" {
		config.image = image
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
	previous, err := program.previousState(ctx)
	if err != nil {
		return err
	}

	image, err := program.ensureImage(ctx, plan.image())
	if err != nil {
		return err
	}

	err = plan.checkServe(ctx, previous.Served)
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

	next.Served, err = releasePages(ctx, previous.Served, func(page servedPage) bool {
		return !needsContainer && plan.isServed() && page == plan.page()
	})
	plan.note("Tailscale still has the old address, which neko down removes", err)

	if needsContainer {
		err = removeContainer(ctx)
		if err != nil {
			return err
		}
	}

	if plan.isServed() && !slices.Contains(next.Served, plan.page()) {
		next.Served = append(next.Served, plan.page())
	}

	// Written before anything starts, so that `down` can clean up after a failure.
	err = next.write(plan.directories.stateFile())
	if err != nil {
		return err
	}

	err = plan.startAndServe(ctx, needsContainer)
	if err != nil {
		return err
	}

	next.URLs, next.Notes = plan.urls(), plan.notes

	return next.write(plan.directories.stateFile())
}

// startAndServe serves the page last. Until the container holds http_port, the port may belong to
// another program, which would then show up in the tailnet.
func (plan *roomPlan) startAndServe(ctx context.Context, needsContainer bool) error {
	if needsContainer {
		err := plan.startContainer(ctx)
		if err != nil {
			return err
		}
	}

	return plan.serve(ctx)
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

// checkServe falls back to this computer only when `tailscale auto` allows it. A port that belongs
// to something else is always an error, because the user has to choose another one.
func (plan *roomPlan) checkServe(ctx context.Context, previous []servedPage) error {
	if !plan.isServed() {
		return nil
	}

	status, err := readServeStatus(ctx)
	if err == nil {
		return status.checkPage(plan.page(), previous)
	}

	if plan.config.tailscale == modeOn {
		return err
	}

	plan.node = tailnetNode{}
	plan.note("Only this computer can connect", err)

	return nil
}

func (plan *roomPlan) serve(ctx context.Context) error {
	if !plan.isServed() {
		return nil
	}

	err := serve(ctx, plan.page())
	if err != nil && plan.config.tailscale == modeOn {
		return fmt.Errorf("neko started, but only this computer can connect: %w", err)
	}

	if err != nil {
		// The address stays, because the container already uses it for the video.
		plan.node.host = ""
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
	err := plan.createProfile(ctx)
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

// createProfile starts from the profile of the image, whose preferences block the location, the
// camera and the microphone. The volume would hide it.
func (plan *roomPlan) createProfile(ctx context.Context) error {
	profile := plan.directories.profile(plan.application)

	err := os.MkdirAll(profile, privateDirectory)
	if err != nil {
		return err
	}

	entries, err := os.ReadDir(profile)
	if err != nil || len(entries) > 0 {
		return err
	}

	err = copyImageDirectory(ctx, plan.image(), plan.application.profileTarget(plan.usesNvidia), profile)
	if err != nil {
		// A partial copy would look like a finished profile the next time.
		return errors.Join(err, os.RemoveAll(profile))
	}

	return nil
}

func (plan *roomPlan) nextState(imageID string, settings []byte) runningState {
	parts := slices.Concat([]string{imageID, string(settings)}, plan.containerArgs())
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))

	return runningState{
		Fingerprint: hex.EncodeToString(sum[:]),
		Image:       plan.image(),
		ImageID:     imageID,
		UsesNvidia:  plan.usesNvidia,
		URLs:        plan.urls(),
		Notes:       plan.notes,
	}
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
	state, err := program.previousState(ctx)
	if err != nil {
		return err
	}

	remaining, servedErr := releasePages(ctx, state.Served, nil)

	err = removeContainer(ctx)
	if err != nil {
		return err
	}

	if servedErr != nil {
		state.Served = remaining

		return errors.Join(
			fmt.Errorf("neko is stopped, but its address is still in the tailnet; run neko down again: %w", servedErr),
			state.write(program.directories.stateFile()),
		)
	}

	err = os.RemoveAll(program.directories.state)
	if err != nil {
		return err
	}

	program.printf("neko is stopped.\n")

	return nil
}

func (program *program) logs(ctx context.Context, isFollowed bool) error {
	err := streamCommand(ctx, program.stdout, program.stderr,
		"podman", "logs", fmt.Sprintf("--follow=%t", isFollowed), containerName)
	if ctx.Err() != nil {
		return nil //nolint:nilerr // Ctrl+C is how the user stops following the logs.
	}

	return err
}

// update also downloads the image of a room started with `up --image`.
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
	if err != nil || !running {
		return err
	}

	state, err := readState(program.directories.stateFile())
	if err == nil && state.Image != plan.image() {
		err = program.pull(ctx, state.Image)
		if err != nil {
			return err
		}
	}

	program.printf("Run neko up to restart with the new image.\n")

	return nil
}

var errRunning = errors.New("neko is running; run neko down first")

func (program *program) reset(ctx context.Context, image string) error {
	chosen, err := program.chooseApplication(image)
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

func (program *program) chooseApplication(image string) (application, error) {
	if image != "" {
		return findApplication(image)
	}

	config, err := loadConfig(program.directories.configFile())
	if err != nil {
		return application{}, err
	}

	return findApplication(config.image)
}

func (program *program) confirm(question string) (bool, error) {
	program.printf("%s [y/N] ", question)

	answer, err := bufio.NewReader(program.stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}

	return strings.EqualFold(strings.TrimSpace(answer), "y"), nil
}
