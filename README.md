# Toolbox

Command-line programs for personal use, written in Go.

- [`gorun`](cmd/gorun/README.md): runs a Go file as a script
- [`grab`](cmd/grab/README.md): installs programs from GitHub releases
- [`neko`](cmd/neko/README.md): a shared browser in rootless Podman, with NVIDIA and Tailscale

## Install

It needs Git and Go 1.27. Run the same command again to update:

```bash
curl -fsSL https://raw.githubusercontent.com/8-six/toolbox/main/install.sh | bash
```

For only some programs, end the command with `bash -s -- neko`. The code stays in `~/.local/share/toolbox`, and the programs go to `~/go/bin`, which must be in `PATH`.

To uninstall one, and keep its settings and data:

```bash
go -C ~/.local/share/toolbox/cmd clean -i ./neko
```

This does not stop a running browser: run `neko down` first.

## Skills

Instructions for coding agents, in `.agents/skills`:

- [`anti-slop`](.agents/skills/anti-slop/SKILL.md): keeps filler out of text, code and configuration
- [`golang`](.agents/skills/golang/SKILL.md): the Go style of this repository
- [`notebook`](.agents/skills/notebook/SKILL.md): tasks, plans and memory of a repository, kept in Git. It needs Python 3.12

After the install above, this makes `notebook` available to Claude Code in every project:

```bash
mkdir -p ~/.claude/skills
ln -s ~/.local/share/toolbox/.agents/skills/notebook ~/.claude/skills/
```

## Test

```bash
go -C cmd test ./...
python3 .agents/skills/notebook/scripts/test_notebook.py
```

The workflow also runs golangci-lint and govulncheck when `cmd/` changes.

## Format

```bash
dprint fmt
```

[dprint](https://dprint.dev/) formats the Go, Markdown, shell, YAML and JSON files. A workflow checks the format on every push.

## License

[GPL-3.0](LICENSE)
