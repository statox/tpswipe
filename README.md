# tpswipe

Runs a shell command when you do a 3- or 4-finger swipe (north, east, south, west) on
a touchpad. It reads `libinput debug-events`, so it needs read access to the
touchpad device only - not the `input` group, and not root. Go standard library
only.

## Prerequisites

- `libinput-tools` (provides `libinput debug-events`) and coreutils `stdbuf`.
- Read access to the touchpad device for your session, via a udev `uaccess` rule
  scoped to the touchpad:

  ```
  # /etc/udev/rules.d/70-touchpad-uaccess.rules
  SUBSYSTEM=="input", KERNEL=="event*", ATTRS{name}=="VEN_04F3:00 04F3:31D1 Touchpad", TAG+="uaccess"
  ```

  Find your touchpad's name and device with `sudo libinput list-devices`, then
  `sudo udevadm control --reload && sudo udevadm trigger` and log in again.

## Install

From a GitHub release (Linux amd64, static binary):

```sh
VERSION=v0.2.0
gh release download "$VERSION" -R statox/tpswipe -p 'tpswipe-linux-amd64*'
sha256sum -c tpswipe-linux-amd64.sha256
chmod +x tpswipe-linux-amd64
mv tpswipe-linux-amd64 ~/.bin/tpswipe
tpswipe version
```

Without `gh`, download both files from
https://github.com/statox/tpswipe/releases, for example with
`curl -LO https://github.com/statox/tpswipe/releases/download/$VERSION/tpswipe-linux-amd64`
(and the same for `.sha256`), then run the same last four commands. To upgrade,
repeat with the new version and restart the service
(`systemctl --user restart tpswipe`).

From source (needs [mise](https://mise.jdx.dev)):

```sh
VERSION=0.2.0 mise run package
ln -s "$PWD/dist/tpswipe" ~/.bin/tpswipe
```

## Config

`$XDG_CONFIG_HOME/tpswipe/config.json` (default `~/.config/tpswipe/config.json`):

```json
{
  "device": "/dev/input/event4",
  "libinput_path": "libinput",
  "min_distance": 50,
  "action_timeout": "5s",
  "actions": {
    "swipe3_n": "i3-msg workspace prev",
    "swipe3_e": "i3-msg workspace next",
    "swipe3_s": "~/bin/my-script.sh down",
    "swipe3_w": "i3-msg workspace prev",
    "swipe4_e": "i3-msg move container to workspace next"
  }
}
```

| Field | Rules |
|---|---|
| `device` | Required. Absolute path. |
| `libinput_path` | Optional. Default `libinput`. |
| `min_distance` | Optional, > 0. Default `50` (libinput unaccelerated units; real swipes measure ~150-220). |
| `action_timeout` | Optional Go duration, > 0. Default `5s`. |
| `actions` | Required, at least one. Keys: `swipe3_n`, `swipe3_e`, `swipe3_s`, `swipe3_w` (3 fingers) and `swipe4_n`, `swipe4_e`, `swipe4_s`, `swipe4_w` (4 fingers); one `min_distance` applies to both. Values: non-empty shell commands run with `sh -c`. |

Unknown fields are rejected, and every problem is reported at once. Actions run
one at a time, in swipe order. Up to 8 can wait in the queue, and further swipes
are dropped with a warning.

## CLI

```
tpswipe serve   [--config PATH] [-v]   run in the foreground (for systemd)
tpswipe check   [--config PATH] [-v]   validate config and input availability
tpswipe live    [--config PATH] [-v]   show touches and matches in a window
tpswipe version
```

`-v` logs every parsed event, why a swipe was ignored, and action output.

Exit codes:
- `0`: clean shutdown (SIGINT/SIGTERM), or `check` passed.
- `1`: runtime failure, including libinput exiting.
- `2`: usage or config error.

## Live display

`tpswipe live` opens a small X11 window to help you see what the touchpad
reports: a black window with one dot per finger, and at the bottom left the
last matched swipe, e.g. `last match: swipe3_w (#4)`. It is for tuning
`min_distance` and checking your gestures, not for daily use.

```
tpswipe live [--config PATH] [-v]
```

It reads the device directly (the same udev rule as `serve`) and shows matches
only. It never runs actions. It needs `DISPLAY`. The X cookie is read from
`$XAUTHORITY`, falling back to `~/.Xauthority`; without a matching cookie it
connects without authentication.

Fingers already resting on the touchpad when `live` starts appear once they
are lifted and touch the pad again. Modifier keys alone (Super, Shift, Ctrl,
Alt) don't close the window, so i3 shortcuts keep working while it has focus.

Exit codes:
- `0`: window closed, any non-modifier key pressed, or SIGINT/SIGTERM.
- `1`: runtime failure (touch device or libinput ended, X connection lost).
- `2`: config error, or `DISPLAY` unset.

The window is titled and classed `tpswipe`. To have i3 float it:

```
for_window [class="tpswipe"] floating enable
```

Manual check:
1. Run `tpswipe live`: a black window appears with `last match: -`.
2. Touch the pad: one dot per finger, following your fingers.
3. Make a 3- or 4-finger swipe: the text updates to `last match: <name> (#<count>)`.
   Names without a configured action get ` - no action` appended.
4. Press any non-modifier key: the window closes and the command exits 0.
5. With `serve` running meanwhile, its actions keep working.

## Development

Tooling is pinned with [mise](https://mise.jdx.dev):

| Command | Does |
|---|---|
| `mise run test` | unit + end-to-end tests (`go test -race ./...`) |
| `mise run lint` | `gofmt` check + `go vet` |
| `mise run build` | `bin/tpswipe` |
| `mise run run -- serve -v` | run from source |
| `VERSION=0.1.0 mise run package` | static `dist/tpswipe` |

## Publishing a release

Releases are built by GitHub Actions (`.github/workflows/release.yml`), never
from a local machine:

1. Make sure `main` is green locally: `mise run lint && mise run test`.
2. Pick the next version (semver, e.g. `v0.2.1`) and tag the commit on `main`:

   ```sh
   git switch main && git pull
   git tag -a v0.2.1 -m "tpswipe v0.2.1"
   git push origin main v0.2.1
   ```

3. The tag push starts the `release` workflow. It installs the toolchain from
   `mise.toml`, runs lint and tests, builds a static binary with
   `VERSION=0.2.1`, and creates the GitHub release with
   `tpswipe-linux-amd64`, its `tpswipe-linux-amd64.sha256` and generated
   notes. If lint or tests fail, nothing is published.
4. Follow it with `gh run watch -R statox/tpswipe`, then check the release
   page: https://github.com/statox/tpswipe/releases

To redo a failed release, fix the problem on `main`, delete the tag
(`git push origin :refs/tags/v0.2.1 && git tag -d v0.2.1`) and tag again. Once a
release is published, don't reuse its version: publish a new one.

## Running under systemd (i3)

The unit lives in your own setup (e.g. Ansible). This one is an example only:

```ini
# ~/.config/systemd/user/tpswipe.service
[Unit]
Description=tpswipe touchpad gestures

[Service]
ExecStart=%h/.bin/tpswipe serve
Restart=on-failure
RestartSec=2
# SIGTERM only tpswipe, so it can let running actions finish before exiting
KillMode=mixed

[Install]
WantedBy=default.target
```

i3 does not start `graphical-session.target` and a user unit does not inherit
`DISPLAY`. So actions that talk to X (`i3-msg`, `xdotool`) need the environment
imported first. Add this to your i3 config:

```
exec --no-startup-id systemctl --user import-environment DISPLAY XAUTHORITY && systemctl --user restart tpswipe
```

Anything an action leaves running stays in the `tpswipe.service` cgroup and is
killed when the service stops or restarts. Launch long-lived programs outside
it, for example `"swipe3_n": "i3-msg exec firefox"` or
`systemd-run --user --scope firefox`.

On stop, tpswipe waits up to 2 × `action_timeout` for running actions. Keep
`action_timeout` well under half of systemd's `TimeoutStopSec` (default 90s).
