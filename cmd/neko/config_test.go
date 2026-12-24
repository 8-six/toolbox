package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "neko.conf")

	err := os.WriteFile(path, []byte(content), privateFile)
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func TestLoadConfigReadsEveryOption(t *testing.T) {
	path := writeConfig(t, `
# comment
image chrome
	gpu   off
tailscale on
persist yes
guest_control yes
admin_password with spaces # and a hash
user_password guest
http_port 9000
https_port 443
webrtc_port 50000
env NEKO_DESKTOP_SCREEN=1920x1080@60
env VLC_MEDIA=/media/a=b.mp4
`)

	config, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	var printed strings.Builder

	config.write(&printed)

	want := `image google-chrome
gpu off
tailscale on
persist yes
guest_control yes
admin_password ********
user_password ********
http_port 9000
https_port 443
webrtc_port 50000
env NEKO_DESKTOP_SCREEN=1920x1080@60
env VLC_MEDIA=/media/a=b.mp4
`
	if printed.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", printed.String(), want)
	}

	if config.adminPassword != "with spaces # and a hash" {
		t.Errorf("got admin password %q", config.adminPassword)
	}
}

func TestLoadConfigIncludesRelativeFiles(t *testing.T) {
	path := writeConfig(t, "image brave\ninclude local.conf\n")
	local := filepath.Join(filepath.Dir(path), "local.conf")

	err := os.WriteFile(local, []byte("image vivaldi\n"), privateFile)
	if err != nil {
		t.Fatal(err)
	}

	config, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	if config.image != "vivaldi" {
		t.Errorf("got image %q, want the included one", config.image)
	}
}

func TestLoadConfigExplainsMistakes(t *testing.T) {
	tests := map[string]struct {
		content string
		want    string
	}{
		"unknown option":     {content: "\ncolour red", want: "neko.conf:2: colour: unknown option"},
		"unknown image":      {content: "image netscape", want: `:1: image: unknown image "netscape", expected firefox`},
		"missing value":      {content: "gpu", want: ":1: gpu: missing value"},
		"wrong mode":         {content: "gpu on", want: `invalid value "on", expected auto, nvidia, off`},
		"wrong bool":         {content: "persist maybe", want: "expected yes or no"},
		"privileged port":    {content: "http_port 80", want: `invalid port "80", expected 1024 to 65535`},
		"env without value":  {content: "env NEKO_DEBUG", want: "env needs NAME=value"},
		"missing include":    {content: "include gone.conf", want: ":1: include: invalid value: gone.conf does not exist"},
		"include of itself":  {content: "include neko.conf", want: "too many nested includes"},
		"the same passwords": {content: "admin_password a\nuser_password a", want: "must differ"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := loadConfig(writeConfig(t, test.content))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got error %v, want one with %q", err, test.want)
			}
		})
	}
}

func TestLoadConfigNamesOptionBehindEveryManagedVariable(t *testing.T) {
	tests := map[string]string{
		"NEKO_MEMBER_MULTIUSER_ADMIN_PASSWORD": "use admin_password",
		"NEKO_MEMBER_MULTIUSER_USER_PASSWORD":  "use user_password",
		"NEKO_SERVER_BIND":                     "use http_port",
		"NEKO_SESSION_LOCKED_CONTROLS":         "use guest_control",
		"NEKO_WEBRTC_EPR":                      "use webrtc_port",
		"NEKO_WEBRTC_NAT1TO1":                  "use tailscale",
		"NEKO_WEBRTC_TCPMUX":                   "use webrtc_port",
		"NEKO_WEBRTC_UDPMUX":                   "use webrtc_port",
	}

	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := loadConfig(writeConfig(t, "env "+name+"=1"))
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("got error %v, want one with %q", err, want)
			}
		})
	}
}

func FuzzConfigRoundTrip(f *testing.F) {
	f.Add("image brave\nenv A=b=c\nhttp_port 9000")
	f.Add("env =\n\tpersist yes")

	f.Fuzz(func(t *testing.T, content string) {
		if strings.Contains(content, "include") {
			t.Skip("reads other files")
		}

		first := defaultConfig()

		err := first.read(strings.NewReader(content), "neko.conf", 0)
		if err != nil {
			return
		}

		first.adminPassword, first.userPassword = "", ""

		var printed, reprinted strings.Builder

		first.write(&printed)

		second := defaultConfig()

		err = second.read(strings.NewReader(printed.String()), "neko.conf", 0)
		if err != nil {
			t.Fatalf("cannot read its own output %q: %v", printed.String(), err)
		}

		second.adminPassword, second.userPassword = "", ""
		second.write(&reprinted)

		if printed.String() != reprinted.String() {
			t.Errorf("got %q, want %q", reprinted.String(), printed.String())
		}
	})
}
