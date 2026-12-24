// Gorun compiles and runs a Go source file as a script.
//
// Usage:
//
//	gorun file [arguments]
//
// The file may start with a #! line and embed its go.mod, go.sum and go.env in comments:
//
//	#!/usr/bin/env gorun
//
//	// go.mod >>>
//	// :module script
//	// :go 1.27
//	// :require rsc.io/quote v1.5.2
//	// <<< go.mod
//
// Binaries are cached in the user cache directory and removed after 30 days without use.
package main

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const exitUsage = 2

func main() {
	if len(os.Args) < 2 || os.Args[1] == "-h" || os.Args[1] == "--help" {
		_, _ = fmt.Fprintln(os.Stderr, "usage: gorun file [arguments]")

		os.Exit(exitUsage)
	}

	err := run(os.Args[1:])
	_, _ = fmt.Fprintln(os.Stderr, "gorun:", err)

	os.Exit(1)
}

// run replaces the current process with the compiled script, so it returns only on failure.
func run(args []string) error {
	script, err := loadScript(args[0])
	if err != nil {
		return err
	}

	builder, err := newBuilder()
	if err != nil {
		return err
	}

	binary, err := builder.binary(script, time.Now())
	if err != nil {
		return err
	}

	err = unix.Exec(binary, args, os.Environ())

	return fmt.Errorf("run %s: %w", binary, err)
}
