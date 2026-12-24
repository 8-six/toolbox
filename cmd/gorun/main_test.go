package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// asGorun makes the test binary behave as gorun, so the tests run the real command line.
const asGorun = "TEST_AS_GORUN"

func TestMain(tests *testing.M) {
	if os.Getenv(asGorun) != "" {
		main()
	}

	tests.Run()
}

type result struct {
	stdout string
	stderr string
	code   int
}

func setup(t *testing.T) string {
	t.Helper()

	goCache, err := exec.CommandContext(t.Context(), "go", "env", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("GOCACHE", strings.TrimSpace(string(goCache)))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv(asGorun, "1")

	directory := t.TempDir()
	t.Chdir(directory)

	return directory
}

func gorunPath(t *testing.T) string {
	t.Helper()

	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func execute(t *testing.T, name string, args ...string) result {
	t.Helper()

	var stdout, stderr bytes.Buffer

	command := exec.CommandContext(t.Context(), name, args...)
	command.Stdout = &stdout
	command.Stderr = &stderr

	err := command.Run()
	if err != nil && command.ProcessState == nil {
		t.Fatal(err)
	}

	return result{
		stdout: stdout.String(),
		stderr: stderr.String(),
		code:   command.ProcessState.ExitCode(),
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()

	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(path, []byte(content), 0o700)
	if err != nil {
		t.Fatal(err)
	}
}

func printer(text string) string {
	return `package main

func main() { print("` + text + `") }
`
}

func TestShebangKeepsArgumentsAndExitCode(t *testing.T) {
	directory := setup(t)
	path := filepath.Join(directory, "with space", "noext")
	want := result{
		stdout: `["a" "b c" "-h"]`,
		code:   3,
	}

	write(t, path, "#!"+gorunPath(t)+`
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Printf("%q", os.Args[1:])
	os.Exit(3)
}
`)

	for _, name := range []string{"first run", "cached run"} {
		t.Run(name, func(t *testing.T) {
			got := execute(t, path, "a", "b c", "-h")
			if got != want {
				t.Errorf("%s = %+v, want %+v", path, got, want)
			}
		})
	}
}

func TestMistakesAreExplained(t *testing.T) {
	setup(t)

	write(t, "ok.go", printer("ok"))
	write(t, "bad.go", `#!/usr/bin/env gorun
package main

func main() { nope() }
`)

	path := os.Getenv("PATH")

	tests := []struct {
		name string
		args []string
		path string
		code int
		want string
	}{
		{
			name: "no arguments",
			path: path,
			code: 2,
			want: "usage:",
		},
		{
			name: "help",
			args: []string{"--help"},
			path: path,
			code: 2,
			want: "usage: gorun file [arguments]",
		},
		{
			name: "missing file",
			args: []string{"none.go"},
			path: path,
			code: 1,
			want: "no such file",
		},
		{
			name: "compile error",
			args: []string{"bad.go"},
			path: path,
			code: 1,
			want: "bad.go:4:",
		},
		{
			name: "no go command",
			args: []string{"ok.go"},
			code: 1,
			want: "install Go",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("PATH", test.path)

			got := execute(t, gorunPath(t), test.args...)
			if got.code != test.code || got.stdout != "" || !strings.Contains(got.stderr, test.want) {
				t.Errorf("gorun %q = %+v, want code %d and %q", test.args, got, test.code, test.want)
			}
		})
	}
}
