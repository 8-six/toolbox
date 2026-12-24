package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	containerName  = "neko"
	containerLabel = "toolbox=neko"
	loopback       = "127.0.0.1"

	// The browser runs as user 1000 in every image. It maps to the caller, who then owns the profile.
	browserUser = "keep-id:uid=1000,gid=1000"
)

// A roomPlan holds every automatic choice, so that `up`, `config`, `status` and `doctor` agree.
type roomPlan struct {
	config      roomConfig
	application application
	usesNvidia  bool
	encoder     string
	isPersisted bool
	node        tailnetNode
	notes       []string
	directories directories
}

func (program *program) plan(ctx context.Context, config roomConfig) (roomPlan, error) {
	chosen, err := program.findSupported(config.image)
	if err != nil {
		return roomPlan{}, err
	}

	plan := roomPlan{config: config, application: chosen, directories: program.directories}

	if config.gpu != modeOff {
		plan.encoder, err = program.findEncoder(ctx, chosen)
		if err != nil && config.gpu == modeNvidia {
			return roomPlan{}, err
		}

		plan.usesNvidia = err == nil
		plan.note("GPU off", err)
	}

	if config.tailscale != modeOff {
		plan.node, err = findTailnetNode(ctx)
		if err != nil && config.tailscale == modeOn {
			return roomPlan{}, err
		}

		plan.note("Only this computer can connect", err)
	}

	plan.isPersisted = config.persist && chosen.profile != ""
	if config.persist && !plan.isPersisted {
		plan.notes = append(plan.notes, fmt.Sprintf("Profile not kept: %s has no profile to save", chosen.name))
	}

	return plan, nil
}

func (plan *roomPlan) note(effect string, reason error) {
	if reason != nil {
		plan.notes = append(plan.notes, fmt.Sprintf("%s: %v", effect, reason))
	}
}

func (plan *roomPlan) isServed() bool {
	return plan.node.host != ""
}

func (plan *roomPlan) image() string {
	return registryHost + "/" + plan.application.repository(plan.usesNvidia) + ":" + imageTag
}

func (plan *roomPlan) localURL() string {
	return "http://localhost:" + strconv.Itoa(plan.config.httpPort)
}

func (plan *roomPlan) page() servedPage {
	return servedPage{Host: plan.node.host, Port: plan.config.httpsPort, Target: plan.config.serveTarget()}
}

func (config *roomConfig) serveTarget() string {
	return "http://" + loopback + ":" + strconv.Itoa(config.httpPort)
}

func (plan *roomPlan) urls() []string {
	if !plan.isServed() {
		return []string{plan.localURL()}
	}

	return []string{"https://" + net.JoinHostPort(plan.node.host, strconv.Itoa(plan.config.httpsPort)), plan.localURL()}
}

// Neko's process manager starts as root inside the container.
func (plan *roomPlan) containerArgs() []string {
	mediaAddress := loopback
	if plan.node.address != "" {
		mediaAddress = plan.node.address
	}

	args := []string{
		"run", "--detach", "--pull=never",
		"--name=" + containerName, "--label=" + containerLabel,
		// Chromium refuses a profile locked under another host name.
		"--hostname=" + containerName,
		"--userns=" + browserUser, "--user=0:0",
		"--shm-size=2g",
		fmt.Sprintf("--publish=%s:%d:8080", loopback, plan.config.httpPort),
		// WebRTC tells the browser this port, so it must be the same on both sides.
		fmt.Sprintf("--publish=%s:%[2]d:%[2]d/udp", mediaAddress, plan.config.webrtcPort),
		"--volume=" + plan.directories.settings() + ":/etc/neko/neko.yaml:ro",
		"--env=NEKO_WEBRTC_UDPMUX=" + strconv.Itoa(plan.config.webrtcPort),
		"--env=NEKO_WEBRTC_NAT1TO1=" + mediaAddress,
	}

	if plan.usesNvidia {
		args = append(args, "--device="+nvidiaDevice+"=all")
	}

	if plan.isPersisted {
		profile := plan.directories.profile(plan.application)
		args = append(args,
			"--volume="+profile+":"+plan.application.profileTarget(plan.usesNvidia),
			"--volume="+plan.directories.policies()+":"+plan.application.policy+":ro",
		)
	}

	for _, name := range slices.Sorted(maps.Keys(plan.config.env)) {
		args = append(args, "--env="+name+"="+plan.config.env[name])
	}

	return append(args, plan.image())
}

// settings holds the passwords, which would show in `podman inspect` as environment variables.
// JSON is valid YAML, the format that Neko expects.
func (plan *roomPlan) settings() ([]byte, error) {
	settings := map[string]any{
		"member": map[string]any{
			"provider": "multiuser",
			"multiuser": map[string]any{
				"admin_password": plan.config.adminPassword,
				"user_password":  plan.config.userPassword,
			},
		},
		"session": map[string]any{"locked_controls": !plan.config.guestControl},
	}

	if plan.usesNvidia && !plan.config.setsVideo() {
		settings["capture"] = map[string]any{
			"video": map[string]any{
				"codec":    "h264",
				"pipeline": pipelineFor(plan.encoder, plan.config.env["NEKO_DESKTOP_SCREEN"]),
			},
		}
	}

	content, err := json.Marshal(settings)
	if err != nil {
		return nil, fmt.Errorf("write the Neko settings: %w", err)
	}

	return content, nil
}

func (config *roomConfig) setsVideo() bool {
	for name := range config.env {
		if strings.HasPrefix(name, "NEKO_CAPTURE_VIDEO_") {
			return true
		}
	}

	return false
}

type directories struct {
	config string
	data   string
	state  string
}

func findDirectories() (directories, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return directories{}, fmt.Errorf("find the home directory: %w", err)
	}

	return directories{
		config: xdgDirectory("XDG_CONFIG_HOME", home, ".config"),
		data:   xdgDirectory("XDG_DATA_HOME", home, ".local/share"),
		state:  xdgDirectory("XDG_STATE_HOME", home, ".local/state"),
	}, nil
}

func (directories directories) configFile() string {
	return filepath.Join(directories.config, "neko.conf")
}

func (directories directories) settings() string {
	return filepath.Join(directories.state, "neko.yaml")
}

func (directories directories) policies() string {
	return filepath.Join(directories.state, "policies.json")
}

func (directories directories) stateFile() string {
	return filepath.Join(directories.state, "state.json")
}

func (directories directories) profile(chosen application) string {
	return filepath.Join(directories.data, chosen.name)
}

// The XDG specification says to ignore relative paths.
func xdgDirectory(variable, home, fallback string) string {
	base := os.Getenv(variable)
	if !filepath.IsAbs(base) {
		base = filepath.Join(home, fallback)
	}

	return filepath.Join(base, "neko")
}
