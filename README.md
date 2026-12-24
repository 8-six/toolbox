# Toolbox

Command-line programs for personal use, written in Go.

- [`gorun`](cmd/gorun/README.md): runs a Go file as a script
- [`grab`](cmd/grab/README.md): installs programs from GitHub releases
- [`neko`](cmd/neko/README.md): a shared browser in rootless Podman, with NVIDIA and Tailscale

## Install

It needs Git, Go 1.27, and [GitHub CLI](https://cli.github.com/) logged in with `gh auth login`, because this repository is private. Run the same command again to update:

```bash
gh api -H "Accept: application/vnd.github.raw" repos/8-six/toolbox/contents/install.sh | bash
```

For only some programs, end the command with `bash -s -- neko`. The code stays in `~/.local/share/toolbox`, and the programs go to `~/go/bin`, which must be in `PATH`.

To uninstall one, and keep its settings and data:

```bash
go -C ~/.local/share/toolbox/cmd clean -i ./neko
```

This does not stop a running browser: run `neko down` first.

## Test

```bash
go -C cmd test ./...
```

The workflow also runs golangci-lint and govulncheck when `cmd/` changes.

## Format

```bash
dprint fmt
```

[dprint](https://dprint.dev/) formats the Go, Markdown, shell, YAML and JSON files. A workflow checks the format on every push.

## License

[GPL-3.0](LICENSE)
