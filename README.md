# Toolbox

Command-line programs for personal use, written in Go.

- [`gorun`](cmd/gorun/README.md): runs a Go file as a script
- [`neko`](cmd/neko/README.md): a shared browser in rootless Podman, with NVIDIA and Tailscale

## Test

```bash
go -C cmd test ./...
```

The workflow also runs golangci-lint and govulncheck when `cmd/` changes.

## License

[GPL-3.0](LICENSE)
