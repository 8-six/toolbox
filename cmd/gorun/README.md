# gorun

Runs a Go file as a script. It compiles the file on the first run and starts the saved binary on the next ones.

## Install

It needs Go to build, and `go` in `PATH` to run scripts.

```bash
gh api -H "Accept: application/vnd.github.raw" repos/8-six/toolbox/contents/install.sh | bash -s -- gorun
```

The [main README](../../README.md#install) explains what this command needs. Go installs the program in `~/go/bin`, which must be in `PATH`.

## Use

```bash
gorun hello.go <arguments>
```

To run the file by its name, start it with this line and make it executable with `chmod +x`:

```go
#!/usr/bin/env gorun
package main

func main() { println("hello") }
```

The script receives the arguments, the environment and the working directory unchanged, and its exit code is kept.

## Dependencies

A script can carry its own `go.mod`, `go.sum` and `go.env` in comments. The `:` is optional:

```go
#!/usr/bin/env gorun

// go.mod >>>
// :module script
// :go 1.27
// :require rsc.io/quote v1.5.2
// <<< go.mod

package main

import "rsc.io/quote"

func main() { println(quote.Go()) }
```

Add `go.sum` the same way to pin the checksums too. `go.env` has one `NAME=value` per line, such as `CGO_ENABLED=1`, which is off by default.

## Cache

The binaries are in `~/.cache/gorun`, and follow `XDG_CACHE_HOME`. A script is compiled again when its content, its path or the Go version changes. A binary not used for 30 days is deleted when another script is compiled.

## Test

```bash
go -C cmd test ./gorun
```

The tests compile and run real scripts with the installed Go.
