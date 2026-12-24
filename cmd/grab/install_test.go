package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallAsksFirst(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")

	_, err := computer.try(t, "install", toolProject)
	expectError(t, err, errNoTerminal)

	computer.program.stdin = strings.NewReader("n\n")
	_, err = computer.try(t, "install", toolProject)
	expectError(t, err, errCanceled)

	computer.program.stdin = strings.NewReader("\n")
	expectText(t, computer.run(t, "install", toolProject), "someone/tool", "v1.0", toolAsset, "commands: tool")
	computer.expectVersion(t, "v1.0")
}

func TestReinstallKeepsOneCopy(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject, "https://github.com/Someone/Tool")
	expectText(t, computer.run(t, "install", "--yes", "Someone/TOOL"), "is up to date -- reinstalling")
	computer.expectVersion(t, "v1.0")

	versions, err := filepath.Glob(computer.path(".local/share/grab/projects/someone/tool/v*"))
	if err != nil || len(versions) != 1 {
		t.Errorf("versions = %v, %v", versions, err)
	}
}

func TestOneFailureDoesNotStopTheOthers(t *testing.T) {
	computer := newComputer(t)
	computer.publish("a/broken", "v1.0", map[string][]byte{"broken-linux-amd64.tar.gz": []byte("x")})
	computer.publishTool(t, "1.0")

	output, err := computer.try(t, "install", "--yes", "a/broken", toolProject)
	expectError(t, err, errSome)
	expectText(t, output, "error: a/broken")
	computer.expectVersion(t, "v1.0")
}

func TestVersionWithASlash(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "cli/v1.0", map[string][]byte{
		toolAsset: tarball(t, map[string]string{"tool": fakeELF(t)}),
	})
	computer.run(t, "install", "--yes", toolProject)
	expectText(t, computer.run(t, "list"), "tool cli/v1.0")
}
