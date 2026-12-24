# Neko

Runs a shared browser with [Neko](https://neko.m1k1o.net/docs/v3/introduction) in rootless Podman. People open a page, watch the same browser and take turns controlling it.

> [!CAUTION]
> Whoever has control uses the browser from inside your network. With `persist yes`, they also use the accounts signed in to it.

## Install

It needs Go 1.27 to build, and Podman 4.3 or later to run. Tailscale and the NVIDIA Container Toolkit are optional.

```bash
gh api -H "Accept: application/vnd.github.raw" repos/8-six/toolbox/contents/install.sh | bash -s -- neko
```

The [main README](../../README.md#install) explains what this command needs. Go installs the program in `~/go/bin`, which must be in `PATH`. Then start it:

```bash
neko up
```

The first start downloads the image, creates `~/.config/neko/neko.conf` with new passwords and prints the address.

To complete commands and image names with Tab in bash:

```bash
mkdir -p ~/.local/share/bash-completion/completions
neko completion bash > ~/.local/share/bash-completion/completions/neko
```

`neko completion --help` lists the other shells.

## Commands

| Command                  | Action                                                              |
| ------------------------ | ------------------------------------------------------------------- |
| `neko up [--image name]` | Start the browser, or apply a changed `neko.conf`                   |
| `neko down`              | Stop it, and stop serving it to the tailnet                         |
| `neko logs [-f]`         | Show its logs                                                       |
| `neko update`            | Download the newest image, used by the next `neko up`               |
| `neko status`            | Show the address, the image, the GPU and whether there is an update |
| `neko doctor`            | Check this computer and show how to fix each problem                |
| `neko config`            | Show the final options and the Podman command, without secrets      |
| `neko reset [image]`     | Delete the saved browser profile, after asking                      |

`--image` changes the image only for that start.

## Options

`neko.conf` has one option per line, in the syntax of [kitty](https://sw.kovidgoyal.net/kitty/conf/). Run `neko up` again to apply a change.

| Option                            | Default   | Meaning                                                                                 |
| --------------------------------- | --------- | --------------------------------------------------------------------------------------- |
| `image`                           | `firefox` | Browser or desktop to run                                                               |
| `gpu`                             | `auto`    | `auto`, `nvidia` or `off`                                                               |
| `tailscale`                       | `auto`    | `auto`, `on` or `off`                                                                   |
| `persist`                         | `no`      | Keep logins and history                                                                 |
| `guest_control`                   | `no`      | Let guests take control without asking                                                  |
| `admin_password`, `user_password` | generated | Role of whoever signs in with it                                                        |
| `http_port`                       | `8080`    | Page on this computer                                                                   |
| `https_port`                      | `8443`    | Page on the tailnet                                                                     |
| `webrtc_port`                     | `59000`   | Video, over UDP                                                                         |
| `env`                             |           | Any [option of Neko](https://neko.m1k1o.net/docs/v3/configuration), as `env NAME=value` |
| `include`                         |           | Another file with options                                                               |

Values take no quotes. `env` refuses the options of Neko that would replace the ones above, such as `NEKO_PASSWORD`.

`auto` uses the GPU or Tailscale when it can, and prints the reason when it cannot. `nvidia` and `on` stop with an error instead.

The images are `firefox`, `chrome`, `chromium`, `ungoogled-chromium`, `edge`, `brave`, `vivaldi`, `waterfox`, `opera`, `tor-browser`, `xfce`, `kde`, `remmina` and `vlc`. The last six cannot keep a profile. On ARM computers, `ungoogled-chromium`, `edge`, `waterfox`, `opera` and `tor-browser` do not exist.

## Guests

Each person picks a name when signing in, and the password decides the role. Guests only watch until an admin unlocks the controls on the page.

## Tailscale

Without Tailscale, only this computer can connect. With it, `neko up` also serves the page to your tailnet over HTTPS. Nothing is open to the local network or the internet.

1. Turn on HTTPS in the [DNS page](https://login.tailscale.com/admin/dns) of Tailscale.
2. Let your user run `tailscale` without root:

   ```bash
   pkexec tailscale set --operator="$USER"
   ```

3. If ufw filters your tailnet, open the video port. `tailscale serve` carries only the page, so without this rule it opens with a black screen:

   ```bash
   pkexec ufw allow in on tailscale0 to any port 59000 proto udp
   ```

By default, Tailscale accepts all traffic from your tailnet before ufw sees it, and the rule is not needed. It is needed with `--netfilter-mode=off`, as in [`vanilla-image`](https://github.com/8-six/vanilla-image#tailscale).

Without Tailscale, Chromium may show no video with a `passt` from 2024, as in Ubuntu 24.04. A newer one works.

## NVIDIA

`firefox`, `chrome`, `chromium`, `edge` and `brave` have an NVIDIA version, which uses the GPU for the browser and for the H.264 video. Podman must know the GPU:

```bash
nvidia-ctk cdi list
```

The list must have `nvidia.com/gpu=all`, and `nvidia-smi` must work. There is no NVIDIA version for ARM. Neko warns that its GPU images may not work as expected. If the browser or the video fails, set `gpu off`.

## Files

- `~/.config/neko/neko.conf` has the options and the passwords, readable only by your user.
- `~/.local/share/neko/<image>` has the profile of each browser, with `persist yes`.
- `~/.local/state/neko` has what the running container uses. `neko down` deletes it.

They follow `XDG_CONFIG_HOME`, `XDG_DATA_HOME` and `XDG_STATE_HOME`.

## Test

```bash
go -C cmd test ./neko
```

Each file has its own tests. They run the commands with a fake `podman` and `tailscale` from `testdata/bin`, so they need neither.
