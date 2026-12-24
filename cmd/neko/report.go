package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
)

const ufwConfig = "/etc/ufw/ufw.conf"

var (
	errProblems   = errors.New("some checks failed")
	errPublicConf = errors.New("other users can read the passwords; run chmod 600")
)

func (program *program) showConfig(ctx context.Context) error {
	config, err := loadConfig(program.directories.configFile())
	if err != nil {
		return err
	}

	plan, err := program.plan(ctx, config)
	if err != nil {
		return err
	}

	config.write(program.stdout)

	args := plan.containerArgs()

	for index, argument := range args {
		assignment, isEnv := strings.CutPrefix(argument, "--env=")
		if name, value, _ := strings.Cut(assignment, "="); isEnv {
			args[index] = "--env=" + name + "=" + redactEnv(name, value)
		}
	}

	program.printf("\npodman %s\n", strings.Join(args, " \\\n  "))

	for _, note := range plan.notes {
		program.printf("%s.\n", note)
	}

	return nil
}

func (program *program) status(ctx context.Context) error {
	running, err := isRunning(ctx)
	if err != nil {
		return err
	}

	if !running {
		program.printf("neko is not running.\n")

		return nil
	}

	state, err := readState(program.directories.stateFile())
	if err != nil {
		return err
	}

	image, err := inspectImage(ctx, state.Image)
	if err != nil {
		return err
	}

	program.printRoom(state)
	program.printf("Image: %s (%s)\n", state.Image, image.describe())
	program.printf("GPU: %s\n", map[bool]string{true: "NVIDIA", false: "off"}[state.UsesNvidia])
	program.printf("Update: %s\n", program.describeUpdate(ctx, state.Image, &image))

	return nil
}

func (program *program) describeUpdate(ctx context.Context, name string, image *localImage) string {
	repository := strings.TrimSuffix(strings.TrimPrefix(name, registryHost+"/"), ":"+imageTag)

	isAvailable, err := program.hasUpdate(ctx, repository, image)

	switch {
	case err != nil:
		return fmt.Sprintf("unknown, %v", err)
	case isAvailable:
		return "available, run neko update"
	default:
		return "none"
	}
}

func (program *program) doctor(ctx context.Context) error {
	config, configErr := program.checkConfig()
	if configErr != nil {
		config = defaultConfig()
	}

	podmanErr := checkRootless(ctx)
	failures := []error{
		program.check("Podman", podmanErr),
		program.check("neko.conf", configErr),
	}

	chosen, err := findApplication(config.image)
	if err != nil {
		return err
	}

	if config.gpu != modeOff {
		err = program.check("NVIDIA", checkNvidia(chosen, program.deviceDirectories))
		failures = append(failures, onlyWhen(config.gpu == modeNvidia, err))
	}

	if config.tailscale != modeOff {
		err = program.check("Tailscale", program.checkTailscale(ctx, &config))
		failures = append(failures, onlyWhen(config.tailscale == modeOn, err))
	}

	if podmanErr == nil {
		failures = append(failures, program.check("Ports", checkPorts(ctx, &config)))
	}

	program.printManualChecks(&config)

	if errors.Join(failures...) != nil {
		return errProblems
	}

	return nil
}

func (program *program) check(name string, err error) error {
	if err != nil {
		program.printf("%-10s %v\n", name, err)
	} else {
		program.printf("%-10s ok\n", name)
	}

	return err
}

func onlyWhen(isRequired bool, err error) error {
	if isRequired {
		return err
	}

	return nil
}

func (program *program) checkConfig() (roomConfig, error) {
	path := program.directories.configFile()

	config, err := loadConfig(path)
	if err != nil {
		return roomConfig{}, err
	}

	details, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return config, nil
	}

	if err != nil {
		return roomConfig{}, err
	}

	if details.Mode().Perm()&0o077 != 0 {
		return config, fmt.Errorf("%w %s", errPublicConf, path)
	}

	return config, nil
}

func (program *program) checkTailscale(ctx context.Context, config *roomConfig) error {
	_, err := findTailnetNode(ctx)
	if err != nil {
		return err
	}

	status, err := readServeStatus(ctx)
	if err != nil {
		return err
	}

	state, err := readState(program.directories.stateFile())
	if err != nil {
		return err
	}

	plan := roomPlan{config: *config}

	return status.checkPort(config.httpsPort, plan.serveTarget(), state.ServeTarget)
}

// checkPorts skips a running room, which holds both ports itself.
func checkPorts(ctx context.Context, config *roomConfig) error {
	running, err := isRunning(ctx)
	if err != nil || running {
		return err
	}

	var listen net.ListenConfig

	listener, err := listen.Listen(ctx, "tcp", net.JoinHostPort(loopback, strconv.Itoa(config.httpPort)))
	if err != nil {
		return fmt.Errorf("http_port: %w", err)
	}

	_ = listener.Close() // It only tested the port.

	connection, err := listen.ListenPacket(ctx, "udp", ":"+strconv.Itoa(config.webrtcPort))
	if err != nil {
		return fmt.Errorf("webrtc_port: %w", err)
	}

	_ = connection.Close() // It only tested the port.

	return nil
}

func (program *program) printManualChecks(config *roomConfig) {
	if config.tailscale == modeOff {
		return
	}

	program.printf("\nNot checked, because reading these needs root. Run each once:\n  %s\n", operatorHint)

	content, err := os.ReadFile(ufwConfig)
	if err == nil && strings.Contains(string(content), "ENABLED=yes") {
		program.printf("  pkexec ufw allow in on tailscale0 to any port %d proto udp\n", config.webrtcPort)
	}
}
