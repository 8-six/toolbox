# grab

Installs programs from GitHub releases for your user, without root: archives, AppImages and single programs.

## Install

```bash
gh api -H "Accept: application/vnd.github.raw" repos/8-six/toolbox/contents/install.sh | bash -s -- grab
```

The [main README](../../README.md#install) explains what this command needs. `grab` uses `xz` and `zstd` to open the files that need them, and the login of GitHub CLI for private projects and a higher limit of requests.

For completion with Tab in Bash, which needs the `bash-completion` package:

```bash
mkdir -p ~/.local/share/bash-completion/completions
grab completion bash > ~/.local/share/bash-completion/completions/grab
```

`grab completion --help` lists the other shells.

## Use

```bash
grab install BurntSushi/ripgrep
grab install https://github.com/neovim/neovim@v0.11.0
grab upgrade
```

| Command             | What it does                                                      |
| ------------------- | ----------------------------------------------------------------- |
| `install <project>` | Installs the latest release, or the version after the `@`         |
| `upgrade [name]`    | Upgrades the named projects, or all of them                       |
| `remove <name>`     | Removes the project, but not the settings that its programs saved |
| `list`              | Lists the installed projects                                      |
| `outdated`          | Lists the projects that have a newer release                      |
| `info <name>`       | Shows the version, the files and what was verified                |
| `rollback <name>`   | Returns to the version before the last upgrade, and pins it       |
| `pin <name>`        | Keeps the version when you upgrade. `--off` lets it upgrade again |

The name is that of the project or of a command it installed: both `helium-linux` and `helium` work. `--yes` skips the question, and `list`, `outdated` and `info` have `--json`.

A prerelease is installed only by its version.

## Which file

`grab` shows the file it chose before it asks. It prefers an archive to an AppImage and an AppImage to a single program, and glibc to musl. To choose another one, use a pattern:

```bash
grab install --asset '*musl*' eza-community/eza
```

An archive may have several programs. `--command <program>` chooses which ones become commands. Upgrades keep both choices.

A `.deb` or `.rpm` is not installed, and no script of a project runs. An AppImage runs once, after it is verified, to unpack its menu entry and icon.

## What is verified

- `digest`: the SHA-256 that GitHub computed when the project uploaded the file
- `checksums`: the file of checksums of the release, such as `SHA256SUMS`
- `attestation`: GitHub's proof of which workflow built the file. It needs GitHub CLI logged in

If one of them does not match, nothing is installed. If a project has none, `grab` says so and installs. The first two come from the same release as the file, so they do not protect from someone who took over the project.

## Files

| Place                         | Content                                               |
| ----------------------------- | ----------------------------------------------------- |
| `~/.local/share/grab`         | The projects, each with its current and last versions |
| `~/.local/bin`                | Links to the commands. It must be in `PATH`           |
| `~/.local/share/applications` | Menu entries                                          |

`grab` does not replace a command or a menu entry that it did not install. The versions are read-only, so an app that updates itself has to be upgraded with `grab`.

It does not install the libraries that a program needs from the system, but names those that are missing.

## Test

```bash
go -C cmd test ./grab
```

The tests use a fake GitHub on this computer.
