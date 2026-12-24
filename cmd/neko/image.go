package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	registryHost = "ghcr.io"
	imagePrefix  = "m1k1o/neko/"
	imageTag     = "3"

	architectureAmd64 = "amd64"

	firefoxProfile  = "/home/neko/.mozilla/firefox/profile.default"
	firefoxPolicy   = "/usr/lib/firefox/distribution/policies.json"
	chromiumProfile = "/home/neko/.config/chromium"
	chromiumPolicy  = "/etc/chromium/policies/managed/policies.json"
)

var errArchitecture = errors.New("no image for")

// An application without a profile cannot be persisted: Neko has no policy to stop it from
// forgetting the session, or it is a desktop with no single profile.
type application struct {
	name             string
	aliases          []string
	hasNvidiaVersion bool
	isAmd64Only      bool
	profile          string
	nvidiaProfile    string
	policy           string
}

func applications() []application {
	return []application{
		{name: "firefox", hasNvidiaVersion: true, profile: firefoxProfile, policy: firefoxPolicy},
		{
			name: "google-chrome", aliases: []string{"chrome"}, hasNvidiaVersion: true,
			profile: "/home/neko/.config/google-chrome",
			// The NVIDIA image starts Chrome with Chromium's directory.
			nvidiaProfile: chromiumProfile,
			policy:        "/etc/opt/chrome/policies/managed/policies.json",
		},
		{name: "chromium", hasNvidiaVersion: true, profile: chromiumProfile, policy: chromiumPolicy},
		{name: "ungoogled-chromium", isAmd64Only: true, profile: chromiumProfile, policy: chromiumPolicy},
		{
			name: "microsoft-edge", aliases: []string{"edge"}, hasNvidiaVersion: true, isAmd64Only: true,
			profile: "/home/neko/.config/microsoft-edge",
			policy:  "/etc/opt/edge/policies/managed/policies.json",
		},
		{
			name: "brave", hasNvidiaVersion: true,
			profile: "/home/neko/.config/brave",
			policy:  "/etc/brave/policies/managed/policies.json",
		},
		{
			name:    "vivaldi",
			profile: "/home/neko/.config/vivaldi",
			policy:  "/etc/opt/vivaldi/policies/managed/policies.json",
		},
		{
			name: "waterfox", isAmd64Only: true,
			profile: "/home/neko/.waterfox/profile.default",
			policy:  "/usr/lib/waterfox/distribution/policies.json",
		},
		{name: "opera", isAmd64Only: true},
		{name: "tor-browser", isAmd64Only: true},
		{name: "xfce"},
		{name: "kde"},
		{name: "remmina"},
		{name: "vlc"},
	}
}

func imageNames() []string {
	var names []string

	for _, candidate := range applications() {
		names = append(names, candidate.name)
		names = append(names, candidate.aliases...)
	}

	return names
}

func findApplication(name string) (application, error) {
	var names []string

	for _, candidate := range applications() {
		if candidate.name == name || slices.Contains(candidate.aliases, name) {
			return candidate, nil
		}

		names = append(names, candidate.name)
	}

	return application{}, fmt.Errorf("%w %q, expected %s", errUnknownProgram, name, strings.Join(names, ", "))
}

func (program *program) findSupported(name string) (application, error) {
	found, err := findApplication(name)
	if err != nil {
		return application{}, err
	}

	if found.isAmd64Only && program.architecture != architectureAmd64 {
		return application{}, fmt.Errorf("%w %s: %s", errArchitecture, program.architecture, found.name)
	}

	return found, nil
}

func (application application) repository(usesNvidia bool) string {
	if usesNvidia {
		return imagePrefix + "nvidia-" + application.name
	}

	return imagePrefix + application.name
}

func (application application) profileTarget(usesNvidia bool) string {
	if usesNvidia && application.nvidiaProfile != "" {
		return application.nvidiaProfile
	}

	return application.profile
}

// persistentPolicies changes the image's own policies, because replacing them would also drop
// its extensions and restrictions.
func persistentPolicies(original []byte) ([]byte, error) {
	var document map[string]any

	err := json.Unmarshal(original, &document)
	if err != nil {
		return nil, fmt.Errorf("parse the browser policies: %w", err)
	}

	if policies, isFirefox := document["policies"].(map[string]any); isFirefox {
		disableAll(policies["SanitizeOnShutdown"])
		policies["Homepage"] = map[string]any{"StartPage": "previous-session"}

		if preferences, hasPreferences := policies["Preferences"].(map[string]any); hasPreferences {
			preferences["places.history.enabled"] = true
		}
	} else {
		document["DefaultCookiesSetting"] = 1
		document["RestoreOnStartup"] = 1
	}

	changed, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("write the browser policies: %w", err)
	}

	return changed, nil
}

func disableAll(policy any) {
	switches, isObject := policy.(map[string]any)
	if !isObject {
		return
	}

	for name := range switches {
		switches[name] = false
	}
}
