#!/usr/bin/env bash
# Usage: install.sh [program]...
set -euo pipefail

# Bash reads the whole function before it runs, so a download cut in half does nothing.
main() {
    local directory="${XDG_DATA_HOME:-$HOME/.local/share}/toolbox"
    local tool

    for tool in git go; do
        if ! command -v "$tool" > /dev/null; then
            echo "install.sh: install $tool or add it to PATH" >&2
            exit 1
        fi
    done

    if [[ -d "$directory" ]]; then
        git -C "$directory" pull --ff-only
    else
        # The repository is private. This saves in the clone that git asks gh for the login.
        git clone -c 'credential.https://github.com.helper=!gh auth git-credential' \
            https://github.com/8-six/toolbox "$directory"
    fi

    set -- "${@:-...}"
    go -C "$directory/cmd" install "${@/#/./}"

    echo "Installed in ${GOBIN:-$(go env GOPATH)/bin}"
}

main "$@"
