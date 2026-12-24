package main

import (
	"testing"
)

func TestSecondGrabWaitsForNobody(t *testing.T) {
	computer := newComputer(t)

	lock, err := computer.program.directories.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	_, err = computer.try(t, "upgrade")
	expectError(t, err, errBusy)
}

func TestProjectsWithTheSameName(t *testing.T) {
	computer := newComputer(t)
	files := map[string][]byte{toolAsset: tarball(t, map[string]string{"first": fakeELF(t)})}
	computer.publish("first/tool", "v1.0", files)
	computer.publish("second/tool", "v1.0", map[string][]byte{
		toolAsset: tarball(t, map[string]string{"second": fakeELF(t)}),
	})
	computer.run(t, "install", "--yes", "first/tool", "second/tool")

	_, err := computer.try(t, "remove", "--yes", "tool")
	expectError(t, err, errAmbiguous)

	computer.run(t, "remove", "--yes", "FIRST/tool")

	if computer.exists(".local/bin/first") || !computer.exists(".local/bin/second") {
		t.Error("grab removed the wrong project")
	}
}

func TestFindsAProjectByItsCommand(t *testing.T) {
	computer := newComputer(t)
	computer.publish("someone/tool-linux", "v1.0", map[string][]byte{
		toolAsset: tarball(t, map[string]string{"tool": fakeELF(t)}),
	})
	computer.run(t, "install", "--yes", "someone/tool-linux")
	computer.run(t, "remove", "--yes", "tool")

	if output := computer.run(t, "list"); output != "" {
		t.Errorf("grab list = %q", output)
	}
}

func TestDamagedList(t *testing.T) {
	computer := newComputer(t)
	computer.write(t, ".local/share/grab/installed.json", "{")

	_, err := computer.try(t, "list")
	if err == nil {
		t.Error("grab ignored a damaged list")
	}
}
