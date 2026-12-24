# Toolbox

Command-line programs for personal use, written in Go.

- [`gorun`](cmd/gorun/README.md): runs a Go file as a script
- [`neko`](cmd/neko/README.md): a shared browser in rootless Podman, with NVIDIA and Tailscale

## Install

It needs Git, Go 1.27, and [GitHub CLI](https://cli.github.com/) logged in with `gh auth login`, because this repository is private. Run the same command again to update:

```bash
gh api -H "Accept: application/vnd.github.raw" repos/8-six/toolbox/contents/install.sh | bash
```

For only some programs, end the command with `bash -s -- neko`. The code stays in `~/.local/share/toolbox`, and the programs go to `~/go/bin`, which must be in `PATH`.

From that folder, or from your own clone, [just](https://just.systems/) does the same:

```bash
just install
just update neko
just uninstall gorun neko
```

Without names, each command applies to all programs. `just uninstall` keeps their settings and data, and does not stop a running browser: run `neko down` first.

## Test

```bash
go -C cmd test ./...
```

The workflow also runs golangci-lint and govulncheck when `cmd/` changes.

## License

[GPL-3.0](LICENSE)
