# tpswipe live display - design

Date: 2026-12-13
Status: draft, awaiting approval (builder check done)
Base spec: `superpowers/specs/2026-12-13-tpswipe-design.md` (approved, implemented)

## Intent

Add a `tpswipe live` command that opens a window to help debug and tune gestures:
- a black background;
- each finger on the touchpad drawn as a white dot, live;
- the last matched gesture shown as text.

It's a viewer only. It never runs actions, so it can run next to `serve`. Keep it
minimal.

## Goals

- **The window:**
  - One white dot per finger currently on the pad. A dot disappears when the finger lifts.
  - Text `last match: swipe3_e (#4)`, starting as `last match: -`. The counter
    increments on every match, so a repeated gesture visibly changes the text.
  - Every recognised swipe is shown. A swipe with no action configured gets
    ` - no action` appended, so `live` tells you what `serve` would do (my call).
- **Same matching as `serve`:** same config, same matcher, same threshold.
- **Exit 0** on window close, any key, or SIGINT/SIGTERM.
- **A clean pipeline:** every stage has one job and a typed boundary, and every pure
  stage is tested on its own.
- **A replaceable display:** the X11 code sits behind a small `Display` interface. A
  different backend (a browser page, a GUI library, Wayland) means writing one new
  package; nothing else changes.

## Non-goals

- Trails, fading, pressure, touch size, finger IDs, colours, grids.
- Showing swipes that didn't match, or why (`serve -v` already does that).
- Running actions.
- HiDPI, multiple monitors, any font other than the X core font `fixed`.
- Implementing a second display backend now. Only the interface that allows one is in
  scope.

## Constraints

- **Inherited from the base spec:**
  - Go standard library only, no cgo, and no `require` in `go.mod`.
  - Never needs the `input` group or root.
  - Tests run without a display or a touchpad.
- **New (user decision):** `live` reads `/dev/input/event4` directly to get finger
  positions.
  - This reverses the base non-goal "reading `/dev/input` directly", for `live` only.
    `serve` is unchanged.
  - The existing udev `uaccess` rule already grants this access, since libinput opens
    the same file.
  - Reading is shared: no `EVIOCGRAB`, so the normal pointer is unaffected.
- **Gestures** still come from `libinput debug-events`, through the existing
  `input.Command`.
- **Host:** Xorg + i3, `DISPLAY=:0`, socket `/tmp/.X11-unix/X0`, auth from
  `$XAUTHORITY`.

## Facts checked

- **Why direct reading is needed:** `libinput debug-events` only gives relative,
  averaged deltas. A 3-finger swipe is one delta stream, so it can't show 3 dots.
- **Pad aspect:** `DEVICE_ADDED` reports `size 112x68mm`, an aspect of about 1.65.
- **Kernel structures (amd64):**
  - `struct input_event` is 24 bytes, little-endian: `timeval` (16), `type u16`,
    `code u16`, `value s32`.
  - `EVIOCGABS(ABS_MT_POSITION_X) = 0x80184575` and `..._Y = 0x80184576`. Each returns
    an `input_absinfo` of 6 × `s32`.
  - `ABS_MT_SLOT = 0x2f`. `ABS_MT_TRACKING_ID = 0x39`, where `-1` means the finger
    lifted.
  - `SYN_REPORT = 0` ends a frame. `SYN_DROPPED = 3` means events were lost.

## Approaches considered

1. **Where the dots come from**
   - **Picked: read evdev directly.** It's the only stdlib option that gives absolute
     positions for each finger, and it relies on the stable kernel ABI.
   - Rejected: parsing `libinput record`. It's a second fragile text format, and
     whether it flushes output on a pipe is unverified.
   - Rejected: adding up `debug-events` deltas. That gives one drifting point, not
     fingers.
2. **Window**
   - **Picked: X11 core protocol over the unix socket**, about 400 lines, isolated in
     `internal/display/x11`. It's a real window that needs nothing beyond the running X
     server.
   - Rejected: a browser page (not a real window) and terminal rendering.
   - Either could become a future backend behind `display.Display`.
3. **Display boundary**
   - **Picked (user decision): a backend-neutral `Scene` + a `Display` interface.**
     The pipeline produces a description of what to show; the backend decides how to
     draw it.
   - Rejected: a boundary at the X11 connection. That only allows swapping X11
     libraries, not display technologies.
4. **CLI shape**
   - **Picked: a subcommand `tpswipe live [--config PATH] [-v]`**, consistent with
     `serve` and `check`.
   - Rejected: `serve --live`. It would mix a systemd daemon with an interactive window.

## Design

### Pipeline

```
 SOURCES (I/O)                 RECOGNITION (pure)             VIEW (pure)          DISPLAY (I/O)
 /dev/input/event4 ─RawEvent→ touch.Decoder ─Frame──┐
                                                    ├─→ live.Model ─Scene─→ display.Display
 libinput ─input.Event→ controller.Run+matcher ─name┘   (fold)              (x11 backend)
```

Each arrow is a channel or a function call carrying the named type, and nothing else
crosses a boundary:
- `touch` never sees X11 or matches.
- `live.Model` never sees bytes or sockets.
- The display backend never sees touch, libinput or config.

### Areas

**Touch source** - `internal/touch`, new.
```go
type RawEvent struct{ Type, Code uint16; Value int32 }
func ReadRaw(r io.Reader, out chan<- RawEvent) error     // decodes 24-byte records
type Point struct{ X, Y int32 }                           // device units
type Frame struct{ Contacts []Point }
type Decoder struct{ ... }
func (d *Decoder) Feed(e RawEvent) (Frame, bool)          // pure; MT protocol B
type Range struct{ MinX, MaxX, MinY, MaxY int32 }
func Ranges(f *os.File) (Range, error)                    // EVIOCGABS ioctl
type Source struct{ Device string; Log *slog.Logger }
func (s Source) Run(ctx context.Context, ranges chan<- Range, out chan<- Frame) error
```
- `Decoder.Feed`:
  - tracks slots and their tracking IDs and x/y;
  - emits a `Frame` on `SYN_REPORT`;
  - on `SYN_DROPPED`, clears its state and emits an empty frame.
- `Source.Run`:
  - opens the device and sends its `Range` once, if the ioctl succeeds;
  - streams frames until ctx is done, closing the file to stop the blocking read;
  - returns an error on EOF: a real device never ends, so EOF means it disappeared.

**Matches** - reuses `input.Command`, `matcher` and `controller.Run` unchanged. The
dispatcher is a small `live.MatchFeed` whose `Dispatch(name)` sends the name on a
buffered channel without blocking.

**View model** - `internal/live`, new, pure.
```go
type Model struct{ Contacts []touch.Point; LastMatch string; Count int; Range touch.Range }
func (m Model) WithFrame(f touch.Frame) Model
func (m Model) WithMatch(name string) Model
func (m Model) WithRange(r touch.Range) Model
func (m Model) Scene() display.Scene   // normalises points into 0..1 using Range
```
- Without a range from the device, `Model` normalises against the bounding box of every
  contact it has seen so far, widening as needed. A single point maps to the centre.
  Only the model handles this; `Source` and `Decoder` don't know about it.
- `WithMatch` takes the bound-or-not flag from a `map[string]string` of actions given at
  construction, which adds the ` - no action` suffix.

**Display contract** - `internal/display`, new, pure. The only thing backends depend
on.
```go
type Dot struct{ X, Y float64 }                 // 0..1 pad coordinates, origin top-left
type Scene struct {
    Aspect float64                              // pad width/height, e.g. 1.65
    Dots   []Dot
    Text   string
}
type Display interface {
    Show(Scene) error                           // replace what is shown
    Done() <-chan struct{}                      // closed when the user closes/presses a key
    Close() error
}
func Fit(aspect float64, w, h int) (x, y, fw, fh int) // letterbox helper, pure
```

**X11 backend** - `internal/display/x11`, new.
```go
func Open(display, xauthPath, title string) (*Window, error)  // implements display.Display
```
- **Pure, byte-tested core:**
  - encoders for the requests;
  - decoders: setup reply, `.Xauthority` parser, events;
  - `diff(prev, next) (erase []rect, draw ops)`, so dots don't flicker without double
    buffering.
- **Connecting:**
  - It parses `DISPLAY` as `:N[.S]`, or as an absolute socket path `/path/sock:N`. The
    second form is the test hook.
  - It authenticates with MIT-MAGIC-COOKIE-1.
- **Protocol subset:**
  - `InternAtom`, `CreateWindow` (black background), `ChangeProperty` (`WM_NAME`,
    `WM_CLASS=tpswipe`, `WM_PROTOCOLS`), `OpenFont fixed`, `CreateGC`, `MapWindow`,
    `PolyFillRectangle`, `PolyFillArc`, `ImageText8`.
  - Events: Expose and ConfigureNotify → redraw. KeyPress and `WM_DELETE_WINDOW` →
    close `Done()`.
- **Drawing:**
  - The window starts at 660×400.
  - Dot radius is 1.5% of the short side of the fitted area.
  - The text sits bottom-left.

**Live runner** - `internal/live`.
```go
type Deps struct {
    Check   func(libinputPath, device string) error
    Touch   interface{ Run(ctx context.Context, ranges chan<- touch.Range, out chan<- touch.Frame) error }
    Matches controller.Source                               // libinput events
    Display func() (display.Display, error)
}
func Run(ctx context.Context, cfg config.Config, log *slog.Logger, deps Deps) error
```
- One `select` loop over ranges, frames, matches, `Display.Done()` and ctx. It folds
  each value into `Model`, then calls `Show(model.Scene())` at most every 16ms.
- The throttle never loses the final state: if a change arrives inside the 16ms window,
  a trailing `Show` with the latest model follows. Intermediate matches inside one
  window can be skipped on screen, but the counter shows how many happened.
- It returns nil when the window is closed or on a signal. It returns an error if
  either source ends or the display fails.

**CLI** - `internal/cli`, new `live` subcommand.
- `--config` and `-v` behave as for `serve`.
- Exit 2 when the config is invalid or `DISPLAY` is unset.
- Exit 1 on a runtime failure.
- Exit 0 on close or a signal.

### Error and exit behaviour

| Situation | Result |
|---|---|
| `DISPLAY` unset, or the config is invalid | exit 2 |
| libinput or `stdbuf` missing, or the device unreadable | exit 1, same message as `check` |
| The X connection fails or is lost, or a source ends | exit 1, error logged |
| The window is closed, a key is pressed, or SIGINT/SIGTERM | exit 0 |
| The touch device hits EOF | exit 1 (the device disappeared) |
| `Ranges` fails (ENOTTY on a FIFO in tests) | warn, then the model uses the bounding box of contacts seen so far |

## Testing

- **Unit tests (pure):**
  - **`touch`:**
    - `ReadRaw` on hand-built bytes, including a short read;
    - `Decoder` table tests: 1, 2 and 3 fingers, a lift, slot reuse, `SYN_DROPPED`;
    - the ioctl numbers match the values above.
  - **`live`:** `Model` folds and `Scene()` normalisation. `Run` with fake touch, match
    and display sources: dots follow frames, text and counter follow matches, `Done` →
    nil, cancel → nil.
  - **`display`:** `Fit` letterboxing.
  - **`x11`:**
    - golden bytes for each encoder, including padding;
    - `.Xauthority` and setup-reply parsers;
    - event decoding;
    - `diff`;
    - `Open` against a fake X server (`net.Listen("unix")`) that answers the setup and
      records requests.
  - **`cli`:** `live` with no `DISPLAY` → 2, and with an invalid config → 2.
- **End-to-end:**
  - The built binary runs with `DISPLAY=<tmp>/x.sock:0` pointing at the fake X server.
  - The device is a **FIFO**. The test writes the evdev fixture into it and keeps it
    open, so it blocks like a real device. The ioctl fails with ENOTTY, which exercises
    the range fallback.
  - The fake libinput replays `host-capture.txt` and then holds (`TPSWIPE_HOLD`).
  - The test waits until the fake server has received a `PolyFillArc` and an
    `ImageText8` containing `swipe3_w (#4)` (the final state), then sends SIGTERM and
    expects exit 0.
  - A second scenario closes the FIFO's writer and expects exit 1.
- **Host fixture:** the user captures `timeout 5 cat /dev/input/event4 > testdata/touch-3f.bin`
  during a 3-finger swipe. Until then, the tests use synthetic evdev bytes.
- **Manual check (README):** the window opens black, dots track fingers, the text
  updates, closing works, and `serve` keeps working while `live` runs.

## Left to the builder

- Exact names of unexported helpers, how many raw events and frames each channel
  buffers, and the fake X server's structure.
- The `.Xauthority` entry choice when several match. Prefer family Local + hostname +
  display number, then the first entry for that display number.
- README additions: `live` usage, and the i3 rule
  `for_window [class="tpswipe"] floating enable`.
