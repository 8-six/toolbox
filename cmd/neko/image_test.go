package main

import (
	"encoding/json"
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
