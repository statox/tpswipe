# tpswipe

Runs a shell command when you do a 3-finger swipe (north, east, south, west) on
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
    "swipe3_w": "i3-msg workspace prev"
  }
}
```

| Field | Rules |
|---|---|
| `device` | Required. Absolute path. |
| `libinput_path` | Optional. Default `libinput`. |
| `min_distance` | Optional, > 0. Default `50` (libinput unaccelerated units; real swipes measure ~150-220). |
| `action_timeout` | Optional Go duration, > 0. Default `5s`. |
| `actions` | Required, at least one. Keys: `swipe3_n`, `swipe3_e`, `swipe3_s`, `swipe3_w`. Values: non-empty shell commands run with `sh -c`. |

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
3. Make a 3-finger swipe: the text updates to `last match: <name> (#<count>)`.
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

Releases are built by GitHub Actions (`.github/workflows/release.yml`): pushing
a `v*` tag runs lint and tests, then publishes `tpswipe-linux-amd64` and its
`.sha256` on the release page.

```sh
git tag v0.2.0 && git push origin main v0.2.0
```

Install it by symlinking the packaged binary:

```sh
ln -s "$PWD/dist/tpswipe" ~/.bin/tpswipe
```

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
