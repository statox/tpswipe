# tpswipe - design

Date: 2026-12-13
Status: approved 2026-12-13

## Intent

Run a script when I do a 3-finger swipe on my laptop touchpad (Dell XPS 9320, ELAN
`VEN_04F3:00 04F3:31D1 Touchpad`, `/dev/input/event4`) under X11 + i3.

`libinput-gestures` does this, but it needs the user in the `input` group, which gives
every process the user runs read/write access to all input devices, keyboard included.
The goal is a small, auditable replacement written in Go and owned locally.
Touchpad access comes from a udev `uaccess` rule scoped to the touchpad only. That rule
is set up outside this repo, in the user's Ansible setup repo.

## Goals

- Detect 3-finger swipes in four directions: N, E, S, W.
- Run one configured shell command per direction (typically `i3-msg ...` or a custom
  bash script).
- Ship as a single binary that can be symlinked into `~/.bin/`, with a `serve`
  subcommand that a systemd user unit (written in the Ansible repo) runs as a daemon.
- Have clear areas, each unit tested, plus end-to-end scenarios.
- Log minimally by default and verbosely with a flag for debugging.

## Non-goals (for now)

- 2-finger swipes, 4-finger swipes, pinch, hold, tap.
- Repeating actions while a swipe continues, per-application bindings, live config reload.
- Shipping a systemd unit, udev rule or installer. The Ansible repo owns those.
- Wayland support, and reading `/dev/input` directly. Input comes from `libinput debug-events`.

## Anti-goals

- **No third-party Go dependencies.** Only the standard library. `go.mod` has no `require`.
- **Never needing the `input` group or root** to run.
- **Never letting a slow or hanging action stall gesture reading.**

## Constraints

- **Toolchain:** Go, pinned via mise (`mise.toml`). The dev container has Go 1.27.2.
- **Input source:** the `libinput debug-events --device <path>` subprocess (from the
  `libinput-tools` package). Its stdout is parsed line by line.
- **Tests:** they can't access a real touchpad. End-to-end tests replay recorded
  `libinput debug-events` output through a fake `libinput` executable.
- **No auto-commit.** The repo is not yet under git; whoever implements this runs
  `git init` but leaves committing to the user.

## Approaches considered

1. **How the areas connect**
   - **Picked: a goroutine + channel pipeline.** The input area emits typed events on a
     channel, the controller feeds them to a pure matcher, and matches go to the actions
     area. Each stage can be tested on its own, and replaying a file covers the whole
     pipeline.
   - Rejected: a single synchronous loop (read → parse → match → act). Slightly less
     code, but parsing and control logic get tangled together, which goes against the
     separate-areas requirement.
2. **Config format**
   - **Picked: JSON** via `encoding/json`, with `DisallowUnknownFields` for strict
     validation. The cost is no comments.
   - Rejected: a line-based format like `libinput-gestures`. It allows comments but
     needs a custom parser and gives weaker validation.
3. **Input source.** This was settled earlier in the conversation: parse
   `libinput debug-events` (rather than reading evdev directly, or using XInput 2.4
   gesture grabs), behind a scoped udev rule.

## Gesture semantics

A real capture from the host is in `swipes.txt` at the repo root (171 lines). It holds
N, E, S and W swipes and one cancelled swipe, in that order, plus noise. It moves to
`testdata/host-capture.txt` and serves as the main parser and e2e fixture. Excerpt
(`\t` marks a literal tab):

```
-event4   DEVICE_ADDED            VEN_04F3:00 04F3:31D1 Touchpad    seat0 default group1 ...
 event4   POINTER_MOTION          +9.015s\t  0.00/ -0.38 ( +0.00/ -1.88)
 event4   GESTURE_HOLD_BEGIN      +23.070s\t3
 event4   GESTURE_HOLD_END        +23.246s\t3 cancelled
 event4   GESTURE_SWIPE_BEGIN     +9.189s\t3
 event4   GESTURE_SWIPE_UPDATE    +9.189s\t3  0.22/-2.55 ( 0.23/-2.74 unaccelerated)
 event4   GESTURE_SWIPE_END       +9.322s\t3
 event4   GESTURE_SWIPE_END       +23.667s\t3 cancelled
```

Format facts the parser must handle (all seen in the capture):
- The first column is the device name with a one-character marker: a space, or `-` on
  `DEVICE_ADDED` lines.
- The timestamp is followed by a **tab**. Other columns are separated by runs of spaces.
- In dx/dy pairs the space after `/` appears only for non-negative values
  (`0.22/-2.55`, `0.00/ 0.14`).
- `GESTURE_HOLD_*` events carry a finger count too. A 3-finger HOLD often comes just
  before a 3-finger SWIPE (`HOLD_END ... cancelled` then `SWIPE_BEGIN`). The matcher
  ignores HOLD events.
- Only `GESTURE_SWIPE_*` lines produce events. Every other kind is skipped.

Unaccelerated totals measured from the capture:

| Swipe | dx | dy | distance |
|---|---|---|---|
| N | 25.7 | -221.8 | 223 |
| E | 148.4 | 26.7 | 151 |
| S | -23.5 | 207.9 | 209 |
| W | -173.8 | -69.9 | 187 |
| cancelled | 80.3 | 17.2 | 82 |

The capture has no deliberately short swipe. The libinput version wasn't recorded, so
the doc doesn't depend on it.

- A swipe runs from `GESTURE_SWIPE_BEGIN` to `GESTURE_SWIPE_END`. The matcher adds up
  the **unaccelerated** dx/dy of each `UPDATE`.
- On `END` (not cancelled) with finger count 3, the direction comes from the dominant
  axis of the total movement:
  - `|dy| >= |dx|`: N if dy < 0 (fingers move up), S if dy > 0.
  - otherwise: E if dx > 0, W if dx < 0.
- No match if:
  - `hypot(dx, dy) < min_distance`,
  - the swipe was cancelled,
  - the finger count is not 3, or
  - an END arrives without a BEGIN.
- Ties (`|dx| == |dy|`) resolve to the vertical axis. This is an arbitrary but
  deterministic choice.
- A BEGIN while a swipe is already open discards the open swipe and starts a new one.
- An action fires **once per completed swipe**.

## Areas

Go package layout. `cmd/tpswipe` is the entrypoint and `internal/` holds the areas.

| Area | Package | Responsibility |
|---|---|---|
| CLI entrypoint | `cmd/tpswipe` + `internal/cli` | Parses subcommands and flags (`flag`), sets up `slog`, wires the areas together, maps errors to exit codes. `main` stays a thin call into `cli.Run(args, stdout, stderr) int` so it can be tested. |
| Input parsing | `internal/input` | **Availability:** checks the `libinput` executable is on `PATH` (or at the configured path), and that the device exists and opens for reading. **Stream:** starts the subprocess as `stdbuf -oL <libinput_path> debug-events --device <device>` (builder's call: libinput block-buffers stdout on a pipe, which is why `libinput-gestures` wraps it the same way; `stdbuf` is in coreutils and the availability check verifies it too) and parses each stdout line into an `Event{Kind, Time, Fingers, Dx, Dy, Cancelled}` sent on a channel. Kinds are SwipeBegin, SwipeUpdate and SwipeEnd. All other lines are ignored, and logged at debug level. The parser itself is a pure `ParseLine(string) (Event, bool, error)`. |
| Pattern matcher | `internal/matcher` | A pure state machine: `Feed(Event) (Match, bool)`. `Match{Fingers: 3, Direction: N\|E\|S\|W}`. Has no I/O and no goroutines. |
| Actions | `internal/actions` | Maps a gesture name (`swipe3_n`, ...) to a command from config. On a match, queues the gesture on a buffered channel (capacity 8) without blocking; if the queue is full the gesture is dropped with a warning. One worker goroutine runs queued actions **in order, one at a time** (user decision: two fast swipes must apply in sequence), each as `sh -c <cmd>` with a timeout (`action_timeout`, default 5s) and its own process group so a timeout kills child processes too. stdout and stderr are logged at debug level, and a non-zero exit or timeout is logged at warn. A gesture with no configured action is logged at debug level and ignored. Takes an injectable `Runner` interface so tests don't spawn shells. |
| Config | `internal/config` | Finds, reads and validates the JSON. Returns an immutable `Config` value. |
| Central controller | `internal/controller` | Starts the input stream, loops over the event channel → matcher → actions, and stops on context cancel or stream end. Depends on small interfaces (`Source`, `Dispatcher`), not concrete types. |
| Service endpoint | `internal/service` | What `serve` runs: loads config, runs the availability check, starts the controller under a context cancelled by SIGINT/SIGTERM, and on shutdown - SIGTERM or the stream ending - waits briefly (bounded, e.g. 2× `action_timeout`) for running actions. Builder's call: stream end waits for actions just like SIGTERM, then exits 1. |

Data flow:

```
libinput debug-events ─stdout→ input.Stream ─chan Event→ controller ─Feed→ matcher
                                                            │ Match
                                                            ▼
                                                   actions queue → single worker (in order)
```

## CLI

```
tpswipe serve   [--config PATH] [-v]   run the daemon in the foreground (for systemd)
tpswipe check   [--config PATH] [-v]   validate config + input availability, print result, exit 0/1
tpswipe version                        print version (set via -ldflags at build time)
```

- If `--config` isn't given, the config is read from `$XDG_CONFIG_HOME/tpswipe/config.json`,
  falling back to `~/.config/tpswipe/config.json`.
- `-v` enables debug-level logs: every parsed event, swipe totals, why a swipe didn't
  match, and action output.
- By default the log shows: startup (device, number of configured actions), each
  match + action run, warnings, and errors.
- Logs are text `slog` output to stderr, which journald picks up.
- Exit codes:
  - 0: clean shutdown, or `check` passed.
  - 1: runtime failure. This includes the libinput subprocess exiting unexpectedly:
    `serve` exits 1 rather than restarting itself, and the systemd unit's
    `Restart=on-failure` handles restarts.
  - 2: usage or config error.

## Config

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
| `device` | Required. An absolute path. |
| `libinput_path` | Optional. Default `libinput`. |
| `min_distance` | Optional. A number > 0. Default `50`, in libinput's unaccelerated units (builder's call: real swipes measured 150-220, so 50 rejects brushes but keeps short deliberate swipes). |
| `action_timeout` | Optional. A Go duration > 0. Default `5s`. |
| `actions` | Required. Must have at least one entry. Keys must be one of `swipe3_n`, `swipe3_e`, `swipe3_s` and `swipe3_w`, with non-empty string values. |

- Unknown fields are an error.
- Validation reports **all** problems at once, not just the first.
- A leading `~/` in a command is left for `sh` to expand. No templating.

## Repo tooling (mise)

`mise.toml` pins `go` and defines these tasks:

| Task | Does |
|---|---|
| `build` | `go build -o bin/tpswipe ./cmd/tpswipe`, with the version injected via ldflags |
| `run` | `go run ./cmd/tpswipe {{args}}`, for example `mise run run -- serve -v` |
| `test` | `go test -race ./...` (unit + e2e) |
| `lint` | `gofmt -l` must print nothing, plus `go vet ./...` |
| `package` | `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X ...version=..."` writing `dist/tpswipe` (static linux/amd64). The user symlinks it with `ln -s $PWD/dist/tpswipe ~/.bin/tpswipe`. |

- The README documents prerequisites: `libinput-tools`, and the udev `uaccess` rule (with
  a sample).
- It also covers the systemd and i3 environment caveat: actions that need X require
  `DISPLAY` and `XAUTHORITY` in the unit's environment, for example by running
  `systemctl --user import-environment DISPLAY XAUTHORITY` from the i3 config.
- It shows an example unit for the Ansible repo, as documentation only.

## Testing

- **Unit tests,** one set per area:
  - **parser:** table tests over real and edge lines, including negative values,
    `cancelled`, unrelated events, and malformed lines.
  - **matcher:** sequences of events to the expected matches, covering all four
    directions, threshold, cancel, wrong finger count, orphan END, and BEGIN-while-open.
  - **config:** valid file, each invalid case, multiple errors reported together,
    defaults, and XDG path lookup.
  - **actions:** with a fake runner. Covers dispatch, a missing binding, timeout, in-order execution, queue-full drop, and
    that dispatch doesn't block.
  - **controller:** with a fake source and dispatcher. Covers ordering and shutdown on
    context cancel and on stream end.
  - **availability check:** uses temp files and paths.
  - **CLI:** `Run` with args, checking exit codes and output.
- **End-to-end tests** (in an `e2e/` package):
  - They build the real binary and put a fake `libinput` script first on `PATH`. The
    script `cat`s a recorded fixture (`testdata/*.txt`).
  - They point the config at a temp "device" file and configure actions that append the
    gesture name to a temp file.
  - Then they run `tpswipe serve` until the fake stream ends and check which actions ran. The stream ending makes `serve` exit 1 (builder's call), after running actions finish.
  - Scenarios:
    - one swipe per direction,
    - a cancelled swipe,
    - a too-short swipe,
    - mixed noise lines,
    - libinput missing → `check` fails,
    - invalid config → exit 2,
    - SIGTERM → clean exit 0.
- Fixtures: `testdata/host-capture.txt` (the real capture: expects N, E, S, W, no action for the cancelled swipe), plus small hand-made fixtures derived from its line formats for cases it lacks (short swipe, 2-finger swipe, orphan END).

## Left to the builder

- Exact internal type and function names beyond the interfaces above.
- How generous the e2e timeouts are, and the fixture file names.
- Whether `run` and `build` share an ldflags helper in mise.
