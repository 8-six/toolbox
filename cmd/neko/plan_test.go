package main

import (
	"testing"
)

func TestUpServesOnlyTheTailnetAndThisComputer(t *testing.T) {
	computer := newComputer(t, "")
	computer.connectTailnet(t)

	output := computer.run(t, "up")
	start := computer.onlyStart(t)

	expectContains(t, output, "https://pc.example.ts.net:8443\nhttp://localhost:"+computer.port)
	expectContains(t, start,
		"--publish=127.0.0.1:"+computer.port+":8080 ",
		"--publish=100.64.0.7:59000:59000/udp",
		"--env=NEKO_WEBRTC_NAT1TO1=100.64.0.7",
		"ghcr.io/m1k1o/neko/firefox:3",
	)
	expectMissing(t, start, "secret-")
	expectContains(t, computer.read(t, computer.servedPort(8443)), "http://127.0.0.1:"+computer.port)
	expectContains(t, computer.read(t, computer.program.directories.settings()), `"locked_controls":true`)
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
