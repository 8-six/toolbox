Personal command-line programs, one folder with its own README each, in a single Go module. Its only libraries are
`cobra`, for programs with several commands, and `golang.org/x/sys/unix`, in place of `syscall`. Ask before adding
another.

Skills live in `../.agents/skills`. Load `golang` before touching Go or its configuration, and `anti-slop` before writing
anything, this file included.

## Check

Run from this folder:

```sh
dprint check && golangci-lint fmt --diff && golangci-lint run && go test -race -shuffle=on ./...
```

`dprint fmt` formats every file of the repository, Go included.

## neko

- The fake `podman` and `tailscale` in `neko/testdata/bin` accept any flag. After changing how either is called, run the
  real one: `neko up` as an ordinary user, then open the page and see the video move.
- The images differ from Neko's documentation. Before adding or changing one in `image.go`, read its
  `/etc/neko/supervisord/*.conf` for the real profile path, in the NVIDIA version as well.
- Passwords stay out of arguments, environment variables, logs and `neko config`.

## Commits

Commit to `main` once the check passes. Conventional commit with only a subject, unsigned, without trailers.
