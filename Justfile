set minimum-version := '1.59.0'

set lazy

set default-list
set default-script

set script-interpreter := ['bash', '-euo', 'pipefail']

git := require("git")
go := require("go")

# Install all programs, or only the given ones
install *programs='...':
    {{ go }} -C cmd install {{ prepend('./', programs) }}

# Uninstall all programs, or only the given ones, and keep their settings and data
uninstall *programs='...':
    {{ go }} -C cmd clean -i {{ prepend('./', programs) }}

# Download the newest code, then install all programs, or only the given ones
update *programs='...': _pull (install programs)

_pull:
    {{ git }} pull --ff-only
