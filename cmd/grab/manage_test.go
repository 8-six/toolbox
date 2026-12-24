package main

import (
	"path/filepath"
	"testing"
)

func installAndUpgrade(t *testing.T) *fakeComputer {
	t.Helper()

	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject)
	computer.publishTool(t, "1.1")
	expectText(t, computer.run(t, "upgrade", "--yes"), "v1.0", "v1.1", "(1/1) upgrading tool")
	computer.expectVersion(t, "v1.1")

	return computer
}

func TestUpgradeWithNothingNew(t *testing.T) {
	computer := installAndUpgrade(t)
	expectText(t, computer.run(t, "upgrade"), "there is nothing to do")
}

func TestUpgradeKeepsOneEarlierVersion(t *testing.T) {
	computer := installAndUpgrade(t)
	computer.publishTool(t, "1.2")
	computer.run(t, "upgrade", "--yes", "tool")

	versions, err := filepath.Glob(computer.path(".local/share/grab/projects/someone/tool/v*"))
	if err != nil || len(versions) != 2 {
		t.Errorf("versions = %v, %v", versions, err)
	}
}

func TestRollbackPins(t *testing.T) {
	computer := installAndUpgrade(t)
	expectText(t, computer.run(t, "rollback", "tool"), "returned from v1.1 to v1.0")
	computer.expectVersion(t, "v1.0")
	expectText(t, computer.run(t, "upgrade"), "pinned at v1.0", "there is nothing to do")

	computer.run(t, "pin", "--off", "tool")
	computer.run(t, "upgrade", "--yes")
	computer.expectVersion(t, "v1.1")
}

func TestRollbackWithoutAnEarlierVersion(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject)

	_, err := computer.try(t, "rollback", "tool")
	expectError(t, err, errNoPrevious)
}

func TestPrereleaseIsNotDowngraded(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.publishTool(t, "2.0-beta")
	computer.run(t, "install", "--yes", toolProject+"@v2.0-beta")

	releases := computer.releases[toolProject]
	releases[0], releases[1] = releases[1], releases[0]

	expectText(t, computer.run(t, "upgrade"), "there is nothing to do")
}

func TestRemoveLeavesNothing(t *testing.T) {
	computer := installAndUpgrade(t)
	computer.run(t, "remove", "--yes", "tool")

	if len(computer.commands(t)) > 0 || computer.exists(".local/share/grab/projects/someone") {
		t.Error("files of the project remain")
	}

	if output := computer.run(t, "list"); output != "" {
		t.Errorf("grab list = %q", output)
	}
}

func TestRemoveSeveral(t *testing.T) {
	computer := newComputer(t)

	for _, name := range []string{"a", "b", "c"} {
		computer.publish("x/"+name, "v1", map[string][]byte{name + "-linux-amd64": []byte(fakeELF(t))})
	}

	computer.run(t, "install", "--yes", "x/a", "x/b", "x/c")
	computer.run(t, "remove", "--yes", "a", "b")

	if output := computer.run(t, "list"); output != "c v1\n" {
		t.Errorf("grab list = %q", output)
	}
}

func TestOneUnreachableProjectDoesNotStopTheUpgrade(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.publish("x/gone", "v1", map[string][]byte{"gone-linux-amd64": []byte(fakeELF(t))})
	computer.run(t, "install", "--yes", toolProject, "x/gone")
	computer.publishTool(t, "1.1")
	delete(computer.releases, "x/gone")

	output, err := computer.try(t, "upgrade", "--yes")
	expectError(t, err, errSome)
	expectText(t, output, "x/gone: no release", "(1/1) upgrading tool")
}
