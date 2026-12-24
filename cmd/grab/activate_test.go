package main

import (
	"os"
	"testing"
)

func TestKeepsFilesOfOthers(t *testing.T) {
	for _, name := range []string{".local/bin/tool", ".local/share/applications/tool.desktop"} {
		computer := newComputer(t)
		computer.write(t, name, "mine")
		computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: tarball(t, map[string]string{
			"tool": fakeELF(t), "tool.desktop": toolEntry,
		})})

		output, err := computer.try(t, "install", "--yes", toolProject)
		expectError(t, err, errSome)
		expectText(t, output, computer.path(name)+" already exists")

		if computer.read(t, name) != "mine" {
			t.Errorf("grab replaced %s", name)
		}

		if output := computer.run(t, "list"); output != "" {
			t.Errorf("grab list = %q", output)
		}
	}
}

func TestUpgradeRemovesOldCommands(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: tarball(t, map[string]string{
		"tool": fakeELF(t), "old": fakeELF(t),
	})})
	computer.run(t, "install", "--yes", toolProject)
	computer.publishTool(t, "1.1")
	computer.run(t, "upgrade", "--yes")

	if commands := computer.commands(t); len(commands) != 1 || !commands["tool"] {
		t.Errorf("commands = %v", commands)
	}
}

func TestFailedUpgradeKeepsTheVersion(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject)
	computer.write(t, ".local/bin/new", "mine")
	computer.publish(toolProject, "v1.1", map[string][]byte{toolAsset: tarball(t, map[string]string{
		"tool": fakeELF(t), "new": fakeELF(t),
	})})

	_, err := computer.try(t, "upgrade", "--yes")
	expectError(t, err, errSome)
	computer.expectVersion(t, "v1.0")
}

func TestVersionsAreReadOnly(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject)

	for _, name := range []string{"", "/tool-1.0", "/tool-1.0/tool"} {
		information, err := os.Stat(computer.path(".local/share/grab/projects/someone/tool/current" + name))
		if err != nil {
			t.Fatal(err)
		}

		if information.Mode()&writeBits != 0 {
			t.Errorf("%q has the mode %s", name, information.Mode())
		}
	}
}
