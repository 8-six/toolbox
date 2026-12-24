---
name: golang
description: Go code style of this repository. Use when writing, editing or reviewing any .go file, go.mod or .golangci.yml.
---

Google's [Go style](https://google.github.io/styleguide/go/) applies, and the rules below win where they differ.
Comments follow the `anti-slop` skill.

## Code must breathe

A function reads as **steps**, and a blank line separates two steps. A step is one acquired thing with its `defer`, one
value with its check, or one run of calls that build a single thing.

Together, without a blank line:

- an acquisition, its error check and its `defer`;
- a value and the `if` that checks it;
- a run of calls that build or print one thing.

Apart, with a blank line:

- before a `return`, `if`, `switch`, `select`, `for`, `go` or `defer` that follows other statements;
- after a closing brace followed by more code;
- between two acquisitions.

```go
func loadSettings(path string) (*Settings, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open the settings: %w", err)
	}
	defer file.Close()

	var settings Settings

	err = json.NewDecoder(file).Decode(&settings)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	settings.applyDefaults()

	return &settings, nil
}
```

The happy path stays at the lowest indent. A function longer than a screen is several steps that want names.

## Names

- Every name is made of whole words: `for index, entry := range entries`, `reader`, `response`. The exceptions are `err`,
  `ctx`, `t`, `f` and `b` in tests, and type parameters.
- A receiver is a word too, the same on every method of the type: `func (config *roomConfig)`. This replaces Google's
  one-letter receivers.
- A function that returns something is a noun (`serveTarget`), one that acts is a verb (`removeContainer`).
- A bool is a yes or no question, never negative: `isPersisted`, `hasUpdate`.
- A map is `valueByKey`, a slice is plural, and a plain number carries its unit: `sizeBytes`.
- A name is exported only for another package. A `package main` exports nothing.

## Errors

- Context says what was being done: `fmt.Errorf("parse %s: %w", path, err)`. The words "failed to" add nothing.
- A message the user can act on includes the command to run.
- An ignored error is `_ =` with the reason, except for printing to the terminal.

## State and interfaces

- State lives in a value passed explicitly. Package-level variables hold only sentinel errors and embedded files.
- An interface appears with its second implementation, in the package that uses it.
- Everything that waits takes a `ctx`, and every call to another program or host has a deadline, unless the user is
  watching its output.

## Tests

- Every `x.go` has its own `x_test.go` beside it. Tests go through the same entry point as a user: for a program,
  its arguments.
- Fakes stand only at the edge of the process: an executable on `PATH`, an `httptest.Server`.
- The name states the behaviour: `TestDownKeepsServeOfOthers`.
- A parser of text that people write gets a fuzz test.

## Done

`golangci-lint fmt --diff`, `golangci-lint run` and `go test -race ./...` print no problem. Then reread each changed
function for steps that do not breathe and names that are not words: the linter sees only part of both. A `//nolint`
names the linter and the reason.
