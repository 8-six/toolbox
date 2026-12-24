package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOlderReplacementIsCompiled(t *testing.T) {
	setup(t)

	past := time.Now().AddDate(-5, 0, 0)

	for _, want := range []string{"old", "new"} {
		write(t, "x.go", printer(want))

		err := os.Chtimes("x.go", past, past)
		if err != nil {
			t.Fatal(err)
		}

		got := execute(t, gorunPath(t), "x.go")
		if got.stderr != want {
			t.Errorf("gorun x.go = %+v, want %q", got, want)
		}

		past = past.AddDate(-1, 0, 0)
	}
}

func TestScriptsWithSimilarPathsStayApart(t *testing.T) {
	setup(t)

	long := strings.Repeat("d", 200)

	for _, path := range []string{"a/_b/x.go", "a_/b/x.go", long + "/" + long + "/x.go"} {
		write(t, path, printer(path))

		got := execute(t, gorunPath(t), path)
		if got.stderr != path {
			t.Errorf("gorun %s = %+v, want %q", path, got, path)
		}
	}
}

func TestWorkingDirectoryDoesNotChangeTheBuild(t *testing.T) {
	setup(t)

	write(t, "bin/go", "#!/bin/sh\necho hijacked\n")
	write(t, "go", "#!/bin/sh\necho hijacked\n")
	write(t, "go.mod", "broken")
	write(t, "go.work", "broken")
	write(t, "x.go", printer("ok"))

	want := result{stderr: "ok"}

	got := execute(t, gorunPath(t), "x.go")
	if got != want {
		t.Errorf("gorun x.go = %+v, want %+v", got, want)
	}
}

func TestParallelFirstRunsShareOneBinary(t *testing.T) {
	setup(t)

	write(t, "x.go", `// go.mod >>>
// :module m
// :go 1.27
// <<< go.mod
`+printer("ok"))

	gorun := gorunPath(t)

	var group sync.WaitGroup

	for range 16 {
		group.Go(func() {
			output, err := exec.CommandContext(t.Context(), gorun, "x.go").CombinedOutput()
			if err != nil || string(output) != "ok" {
				t.Errorf("gorun x.go = %q, %v, want ok", output, err)
			}
		})
	}

	group.Wait()

	entries, err := os.ReadDir(filepath.Join(os.Getenv("XDG_CACHE_HOME"), "gorun"))
	if err != nil || len(entries) != 1 {
		t.Errorf("cache = %v, %v, want one binary", entries, err)
	}
}

func TestCleanRemovesOnlyUnusedBuilds(t *testing.T) {
	builder := builder{cache: t.TempDir()}
	now := time.Now()

	ages := map[string]int{
		"unused":    31,
		"used":      29,
		"build-old": 2,
		"build-new": 0,
	}

	for name, days := range ages {
		path := filepath.Join(builder.cache, name)
		write(t, path, "")

		modified := now.AddDate(0, 0, -days)

		err := os.Chtimes(path, modified, modified)
		if err != nil {
			t.Fatal(err)
		}
	}

	builder.clean(now)

	entries, err := os.ReadDir(builder.cache)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(entries))

	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	want := []string{"build-new", "used"}

	if !slices.Equal(names, want) {
		t.Errorf("clean kept %q, want %q", names, want)
	}
}
