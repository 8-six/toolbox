package main

import (
	"strings"
	"testing"
)

func TestUpServesOnlyTheTailnetAndThisComputer(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)

	output := computer.run(t, "up")
	start := computer.onlyStart(t)

	expectContains(t, output, "https://pc.example.ts.net:8443\nhttp://localhost:"+computer.port)

	want := strings.Join([]string{
		"podman run --detach --pull=never --name=neko --label=toolbox=neko --hostname=neko",
		"--userns=keep-id:uid=1000,gid=1000 --user=0:0 --shm-size=2g",
		"--publish=127.0.0.1:" + computer.port + ":8080 --publish=127.0.0.7:59000:59000/udp",
		"--volume=" + computer.program.directories.settings() + ":/etc/neko/neko.yaml:ro",
		"--env=NEKO_WEBRTC_UDPMUX=59000 --env=NEKO_WEBRTC_NAT1TO1=127.0.0.7",
		"ghcr.io/m1k1o/neko/firefox:3",
	}, " ")
	if start != want {
		t.Errorf("got %q, want %q", start, want)
	}

	expectContains(t, computer.read(t, computer.servedPort(8443)), "http://127.0.0.1:"+computer.port)

	settings := computer.read(t, computer.program.directories.settings())
	if settings != `{"member":{"multiuser":{"admin_password":"secret-admin","user_password":"secret-guest"},`+
		`"provider":"multiuser"},"session":{"locked_controls":true}}` {
		t.Errorf("got settings %s", settings)
	}
}

func TestUpKeepsVideoOptionsOfTheUser(t *testing.T) {
	computer := newComputer(t, "env NEKO_CAPTURE_VIDEO_CODEC=vp9")
	computer.installNvidia(t)
	computer.run(t, "up")

	expectMissing(t, computer.read(t, computer.program.directories.settings()), "capture")
}

func TestDirectoriesFollowXDG(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	t.Setenv("XDG_CONFIG_HOME", "/configuration")
	t.Setenv("XDG_DATA_HOME", "relative/is/ignored")
	t.Setenv("XDG_STATE_HOME", "")

	found, err := findDirectories()
	if err != nil {
		t.Fatal(err)
	}

	want := directories{
		config: "/configuration/neko",
		data:   "/home/someone/.local/share/neko",
		state:  "/home/someone/.local/state/neko",
	}
	if found != want {
		t.Errorf("got %+v, want %+v", found, want)
	}
}
