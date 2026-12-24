package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUpKeepsProfile(t *testing.T) {
	tests := map[string]struct {
		image        string
		hasNvidia    bool
		wantTarget   string
		wantPolicies map[string]any
	}{
		"Firefox": {
			image:      "firefox",
			wantTarget: "firefox:/home/neko/.mozilla/firefox/profile.default",
			wantPolicies: map[string]any{"policies": map[string]any{
				"DisableTelemetry":   true,
				"Homepage":           map[string]any{"StartPage": "previous-session"},
				"Preferences":        map[string]any{"places.history.enabled": true},
				"SanitizeOnShutdown": map[string]any{"Cache": false, "Cookies": false},
			}},
		},
		"Chrome": {
			image:      "chrome",
			wantTarget: "google-chrome:/home/neko/.config/google-chrome",
			wantPolicies: map[string]any{
				"DefaultCookiesSetting": 1, "ExtensionInstallBlocklist": []string{"*"}, "RestoreOnStartup": 1,
			},
		},
		"Chrome on NVIDIA": {
			image:      "chrome",
			hasNvidia:  true,
			wantTarget: "google-chrome:/home/neko/.config/chromium",
			wantPolicies: map[string]any{
				"DefaultCookiesSetting": 1, "ExtensionInstallBlocklist": []string{"*"}, "RestoreOnStartup": 1,
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			computer := newComputer(t, "persist yes\nimage "+test.image)
			if test.hasNvidia {
				computer.installNvidia(t)
			}

			computer.run(t, "up")
			expectContains(t, computer.onlyStart(t), test.wantTarget)

			want, err := json.MarshalIndent(test.wantPolicies, "", "  ")
			if err != nil {
				t.Fatal(err)
			}

			if got := computer.read(t, computer.program.directories.policies()); got != string(want) {
				t.Errorf("got policies %s, want %s", got, want)
			}
		})
	}
}

func TestUpDoesNotKeepProfileOfDesktops(t *testing.T) {
	computer := newComputer(t, "persist yes\nimage xfce")

	expectContains(t, computer.run(t, "up"), "Profile not kept: xfce has no profile to save.")
	expectMissing(t, computer.onlyStart(t), computer.program.directories.data)
}

func TestPersistentPoliciesRejectBrokenFile(t *testing.T) {
	_, err := persistentPolicies([]byte("{"))
	if err == nil {
		t.Error("accepted policies that are not JSON")
	}
}

func TestUpMountsProfileAndPoliciesOfEveryBrowser(t *testing.T) {
	tests := map[string][2]string{
		"brave":              {"/home/neko/.config/brave", "/etc/brave/policies/managed/policies.json"},
		"chrome":             {"/home/neko/.config/google-chrome", "/etc/opt/chrome/policies/managed/policies.json"},
		"chromium":           {"/home/neko/.config/chromium", "/etc/chromium/policies/managed/policies.json"},
		"edge":               {"/home/neko/.config/microsoft-edge", "/etc/opt/edge/policies/managed/policies.json"},
		"firefox":            {"/home/neko/.mozilla/firefox/profile.default", "/usr/lib/firefox/distribution/policies.json"},
		"vivaldi":            {"/home/neko/.config/vivaldi", "/etc/opt/vivaldi/policies/managed/policies.json"},
		"waterfox":           {"/home/neko/.waterfox/profile.default", "/usr/lib/waterfox/distribution/policies.json"},
		"ungoogled-chromium": {"/home/neko/.config/chromium", "/etc/chromium/policies/managed/policies.json"},
	}

	for image, want := range tests {
		t.Run(image, func(t *testing.T) {
			computer := newComputer(t, "persist yes\nimage "+image)
			computer.run(t, "up")

			expectContains(t, computer.onlyStart(t), ":"+want[0]+" ",
				"--volume="+computer.program.directories.policies()+":"+want[1]+":ro")

			reads := computer.calls(t, "podman run --rm --pull=never --network=none --entrypoint=cat ")
			if len(reads) != 1 || !strings.HasSuffix(reads[0], " "+want[1]) {
				t.Errorf("got policy reads %q", reads)
			}
		})
	}
}

func TestUpRefusesImageForAnotherArchitecture(t *testing.T) {
	computer := newComputer(t, "image edge")
	computer.program.architecture = "arm64"

	_, err := computer.try(t, "up")
	if err == nil {
		t.Fatal("started an image that does not exist for this computer")
	}

	expectContains(t, err.Error(), "arm64: microsoft-edge")

	computer.configure(t, "image vivaldi")
	computer.run(t, "up")
}
