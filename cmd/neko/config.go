package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	modeAuto   = "auto"
	modeNvidia = "nvidia"
	modeOff    = "off"
	modeOn     = "on"

	defaultHTTPPort   = 8080
	defaultHTTPSPort  = 8443
	defaultWebRTCPort = 59000

	maxIncludeDepth    = 8
	minUnprivilegedTCP = 1024
	maxPort            = 65535
)

var (
	errIncludeDepth   = errors.New("too many nested includes")
	errInvalidEnv     = errors.New("env needs NAME=value")
	errInvalidPort    = errors.New("invalid port")
	errInvalidValue   = errors.New("invalid value")
	errManagedEnv     = errors.New("this variable is set by another option")
	errMissingValue   = errors.New("missing value")
	errSamePasswords  = errors.New("admin_password and user_password must differ, or every guest is an admin")
	errUnknownOption  = errors.New("unknown option")
	errUnknownProgram = errors.New("unknown image")
)

type roomConfig struct {
	image         string
	gpu           string
	tailscale     string
	persist       bool
	guestControl  bool
	adminPassword string
	userPassword  string
	httpPort      int
	httpsPort     int
	webrtcPort    int
	env           map[string]string
}

func defaultConfig() roomConfig {
	return roomConfig{
		image:      "firefox",
		gpu:        modeAuto,
		tailscale:  modeAuto,
		httpPort:   defaultHTTPPort,
		httpsPort:  defaultHTTPSPort,
		webrtcPort: defaultWebRTCPort,
		env:        map[string]string{},
	}
}

// A missing file is not an error, so that every command works before the first `neko up`.
func loadConfig(path string) (roomConfig, error) {
	config := defaultConfig()

	err := config.readFile(path, 0)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return roomConfig{}, err
	}

	if config.adminPassword != "" && config.adminPassword == config.userPassword {
		return roomConfig{}, fmt.Errorf("%s: %w", path, errSamePasswords)
	}

	return config, nil
}

func (config *roomConfig) readFile(path string, depth int) error {
	if depth > maxIncludeDepth {
		return fmt.Errorf("%s: %w", path, errIncludeDepth)
	}

	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open the configuration: %w", err)
	}
	defer file.Close()

	return config.read(file, path, depth)
}

func (config *roomConfig) read(reader io.Reader, path string, depth int) error {
	scanner := bufio.NewScanner(reader)

	for number := 1; scanner.Scan(); number++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value := splitOption(line)

		err := config.apply(key, value, path, depth)
		if errors.Is(err, fs.ErrNotExist) {
			// Only the main file may be missing, so the include must not look like it.
			err = fmt.Errorf("%w: %s does not exist", errInvalidValue, value)
		}

		if err != nil {
			return fmt.Errorf("%s:%d: %s: %w", path, number, key, err)
		}
	}

	err := scanner.Err()
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}

	return nil
}

func (config *roomConfig) apply(key, value, path string, depth int) error {
	if value == "" {
		return errMissingValue
	}

	var err error

	switch key {
	case "include":
		if !filepath.IsAbs(value) {
			value = filepath.Join(filepath.Dir(path), value)
		}

		return config.readFile(value, depth+1)
	case "env":
		return config.setEnv(value)
	case "image":
		var found application

		found, err = findApplication(value)
		config.image = found.name
	case "admin_password":
		config.adminPassword = value
	case "user_password":
		config.userPassword = value
	default:
		return config.applyTyped(key, value)
	}

	return err
}

func (config *roomConfig) applyTyped(key, value string) error {
	var err error

	switch key {
	case "gpu":
		config.gpu, err = parseChoice(value, modeAuto, modeNvidia, modeOff)
	case "tailscale":
		config.tailscale, err = parseChoice(value, modeAuto, modeOn, modeOff)
	case "persist":
		config.persist, err = parseBool(value)
	case "guest_control":
		config.guestControl, err = parseBool(value)
	case "http_port":
		config.httpPort, err = parsePort(value, minUnprivilegedTCP)
	case "webrtc_port":
		config.webrtcPort, err = parsePort(value, minUnprivilegedTCP)
	case "https_port":
		config.httpsPort, err = parsePort(value, 1)
	default:
		return errUnknownOption
	}

	return err
}

func (config *roomConfig) setEnv(assignment string) error {
	name, value, found := strings.Cut(assignment, "=")
	if !found || name == "" || strings.ContainsAny(name, " \t") {
		return errInvalidEnv
	}

	if option := managingOption(name); option != "" {
		return fmt.Errorf("%w: use %s instead of %s", errManagedEnv, option, name)
	}

	config.env[name] = value

	return nil
}

// write prints the configuration in the syntax of neko.conf, without secrets.
func (config *roomConfig) write(writer io.Writer) {
	_, _ = fmt.Fprintf(writer, "image %s\ngpu %s\ntailscale %s\n", config.image, config.gpu, config.tailscale)
	_, _ = fmt.Fprintf(writer, "persist %s\nguest_control %s\n", yesNo(config.persist), yesNo(config.guestControl))
	_, _ = fmt.Fprintf(writer, "admin_password %s\n", redact(config.adminPassword))
	_, _ = fmt.Fprintf(writer, "user_password %s\n", redact(config.userPassword))
	_, _ = fmt.Fprintf(writer, "http_port %d\nhttps_port %d\n", config.httpPort, config.httpsPort)
	_, _ = fmt.Fprintf(writer, "webrtc_port %d\n", config.webrtcPort)

	for _, name := range slices.Sorted(maps.Keys(config.env)) {
		_, _ = fmt.Fprintf(writer, "env %s=%s\n", name, redactEnv(name, config.env[name]))
	}
}

func splitOption(line string) (key, value string) {
	index := strings.IndexAny(line, " \t")
	if index < 0 {
		return line, ""
	}

	return line[:index], strings.TrimSpace(line[index:])
}

func managingOption(name string) string {
	switch name {
	case "NEKO_MEMBER_MULTIUSER_ADMIN_PASSWORD":
		return "admin_password"
	case "NEKO_MEMBER_MULTIUSER_USER_PASSWORD":
		return "user_password"
	case "NEKO_SESSION_LOCKED_CONTROLS":
		return "guest_control"
	case "NEKO_SERVER_BIND":
		return "http_port"
	case "NEKO_WEBRTC_EPR", "NEKO_WEBRTC_TCPMUX", "NEKO_WEBRTC_UDPMUX":
		return "webrtc_port"
	case "NEKO_WEBRTC_NAT1TO1":
		return "tailscale"
	default:
		return ""
	}
}

func parseChoice(value string, choices ...string) (string, error) {
	if !slices.Contains(choices, value) {
		return "", fmt.Errorf("%w %q, expected %s", errInvalidValue, value, strings.Join(choices, ", "))
	}

	return value, nil
}

func parseBool(value string) (bool, error) {
	switch value {
	case "yes", "true":
		return true, nil
	case "no", "false":
		return false, nil
	default:
		return false, fmt.Errorf("%w %q, expected yes or no", errInvalidValue, value)
	}
}

func parsePort(value string, minimum int) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < minimum || port > maxPort {
		return 0, fmt.Errorf("%w %q, expected %d to %d", errInvalidPort, value, minimum, maxPort)
	}

	return port, nil
}

func yesNo(isYes bool) string {
	if isYes {
		return "yes"
	}

	return "no"
}

func redact(secret string) string {
	if secret == "" {
		return "(generated by neko up)"
	}

	return "********"
}

func redactEnv(name, value string) string {
	for _, word := range []string{"PASSWORD", "SECRET", "TOKEN", "ICESERVERS", "USERS", "URL"} {
		if strings.Contains(name, word) {
			return redact(value)
		}
	}

	return value
}
