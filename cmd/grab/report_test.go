package main

import (
	"encoding/json"
	"testing"
)

func TestJSON(t *testing.T) {
	computer := newComputer(t)

	for _, name := range []string{"list", "outdated"} {
		if output := computer.run(t, name, "--json"); output != "[]\n" {
			t.Errorf("grab %s --json = %q without projects", name, output)
		}
	}

	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject)
	computer.publishTool(t, "1.1")

	for _, args := range [][]string{{"list", "--json"}, {"outdated", "--json"}, {"info", "--json", "tool"}} {
		var reports []projectReport

		err := json.Unmarshal([]byte(computer.run(t, args...)), &reports)
		if err != nil {
			t.Fatal(err)
		}

		if len(reports) != 1 || reports[0].Version != "v1.0" || reports[0].Commands[0] != computer.path(".local/bin/tool") {
			t.Errorf("grab %v = %+v", args, reports)
		}

		if args[0] == "outdated" && reports[0].Latest != "v1.1" {
			t.Errorf("the latest version is %q", reports[0].Latest)
		}
	}
}

func TestOutdatedMarksPinned(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.run(t, "install", "--yes", toolProject)
	computer.publishTool(t, "1.1")
	computer.run(t, "pin", "tool")

	if output := computer.run(t, "outdated"); output != "tool v1.0 -> v1.1 [pinned]\n" {
		t.Errorf("grab outdated = %q", output)
	}
}

func TestWarnsWhenTheShellCannotFindCommands(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	t.Setenv("PATH", "/usr/bin:/bin")
	expectText(t, computer.run(t, "install", "--yes", toolProject), "is not in PATH")
}
