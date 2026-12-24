#!/usr/bin/env bash
set -euo pipefail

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
        git clone -c 'credential.https://github.com.helper=!gh auth git-credential' \
            https://github.com/8-six/toolbox "$directory"
    fi

    set -- "${@:-...}"
    go -C "$directory/cmd" install "${@/#/./}"

    echo "Installed in ${GOBIN:-$(go env GOPATH)/bin}"
}

main "$@"
