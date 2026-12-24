# Toolbox

Command-line programs for personal use.

## Neko

Runs a shared browser with [Neko](https://neko.m1k1o.net/docs/v3/introduction) in rootless Podman. People open a page, watch the same browser and take turns controlling it.

Needs Go 1.27, Podman 4.3 or later, and optionally Tailscale and the NVIDIA Container Toolkit.

```sh
git clone https://github.com/8-six/toolbox
go -C toolbox/cmd install ./neko
neko up
```

The first `neko up` creates `~/.config/neko/neko.conf` with new passwords and prints the address. Edit the file and run `neko up` again to apply a change.

| Command | |
| --- | --- |
| `neko up [--image name]` | Starts the browser, or applies a changed `neko.conf` |
| `neko down` | Stops it, and stops serving it on the tailnet |
| `neko logs [-f]` | Shows its logs |
| `neko update` | Downloads the newest image |
| `neko status` | Shows the address, the image, the automatic choices and whether there is an update |
| `neko doctor` | Checks this computer and shows how to fix each problem |
| `neko config` | Shows the final configuration and the Podman command, without passwords |
| `neko reset [image]` | Deletes the saved browser profile, after asking |

### Access

Without Tailscale, only this computer can connect. With it, `neko up` serves the page to the tailnet over HTTPS on port 8443. [Turn on HTTPS](https://tailscale.com/kb/1153/enabling-https) for the tailnet, then run once:

```sh
pkexec tailscale set --operator=$USER
pkexec ufw allow in on tailscale0 to any port 59000 proto udp
```

`tailscale serve` carries only the page. The video uses UDP port 59000 directly, so without the ufw rule the page opens with a black screen.

Nothing is opened to the local network or the internet.

### Guests

The password decides the role, and each person picks a name. Guests only watch until an admin unlocks the controls on the page, or `guest_control yes` is set.

Whoever has control uses the browser as you: they reach your local network and, with `persist yes`, the accounts signed in to it.

### GPU

With `gpu auto`, Firefox, Chrome, Chromium, Edge and Brave render and encode on an NVIDIA GPU that Podman can reach. Other images use the CPU. Neko warns that its GPU images may not work as expected; `gpu off` goes back to the CPU.

## License

[GPL-3.0](LICENSE)
