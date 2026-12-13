# tpswipe live display Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add `tpswipe live`, which opens a black X11 window showing each touchpad
finger as a white dot and the last matched swipe as text. It never runs actions.

**Architecture:** A four-stage pipeline with typed boundaries:
1. **Sources:** `touch.Source` reads evdev and emits `touch.Frame`; the existing
   `input.Command` emits libinput events.
2. **Recognition:** the pure `touch.Decoder` and the existing matcher via
   `controller.Run`.
3. **View:** the pure `live.Model`, which produces a `display.Scene`.
4. **Display:** the `display.Display` interface, with an X11 wire-protocol backend in
   `internal/display/x11`.

`live.Run` is the single select loop that wires the stages together.

**Tech Stack:** Go 1.27.2 standard library only (`syscall` for the ioctl, `net` for the
X socket, `encoding/binary`), mise tasks.

**Spec:** `superpowers/specs/2026-12-13-tpswipe-live-display-design.md`. It extends
`superpowers/specs/2026-12-13-tpswipe-design.md`.

## Global Constraints

- No third-party modules, so `go.mod` gains no `require`. No cgo.
- **Package boundaries** (spec §Pipeline):
  - `touch` imports nothing from `live`, `display` or `x11`.
  - `display` imports nothing project-internal.
  - `x11` imports only `display`.
  - `live.Model` does no I/O.
- **`live` never runs actions**, and reuses `input.Command`, `matcher` and
  `controller.Run` unchanged.
- **Exit codes:**
  - `0`: window closed, any key, SIGINT/SIGTERM.
  - `1`: runtime failure (a source ended, X connection failed or lost, input check
    failed).
  - `2`: invalid config, or `DISPLAY` unset.
- **Text** is `last match: -` at first, then `last match: <name> (#<count>)`. Append
  ` - no action` when `<name>` isn't a key of `cfg.Actions`.
- **Show throttle:** at most once every **16ms**, always ending on the latest state.
- **Window:**
  - starts at **660×400**, title and `WM_CLASS` `tpswipe`;
  - dot radius is **1.5%** of the short side of the fitted area, minimum 2px;
  - font is the X core font `fixed`, text drawn bottom-left.
- **Fallback aspect** when the pad range is unknown: **1.65** (the measured 112×68mm).
- **Commit after each task** (user instruction). Commit messages end with
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. **The window is resized while dots are shown.** The whole window is cleared and the
   last scene redrawn at the new size, with no stale dots. Covered in Task 6, test
   `TestWindowConfigureNotifyRedrawsAtNewSize`.
2. **The X server dies or closes the connection.** `Done()` closes and `Close()`
   returns an error, so `live` exits 1, not 0 as for a user close. Covered in Task 6,
   test `TestWindowConnectionLostReportsError`, and Task 7, test
   `TestRunDisplayFailureReturnsError`.
3. **The display is slower than the touchpad** (~100+ frames/s). Sources never block;
   the last frame is what ends up shown. Covered in Task 7, test
   `TestRunSlowDisplayShowsLatestFrame`.
4. **`$XAUTHORITY` missing or without a matching entry.** Connect with empty auth
   (`SI:localuser` setups accept it), rather than failing early. Covered in Task 5,
   test `TestPickCookieNoMatch`, and Task 6, test `TestOpenWithoutXauthority`.
5. **An X error packet in response to a request.** It's logged, `Done()` closes, and
   `Close()` returns an error naming the error code and major opcode. Covered in
   Task 6, test `TestWindowXErrorIsFatal`.

## File Structure

```
internal/display/display.go          Scene, Dot, Display, Fit
internal/touch/raw.go                RawEvent, ReadRaw, event constants
internal/touch/decoder.go            Point, Frame, Decoder
internal/touch/source.go             Range, Ranges (ioctl), Source
internal/live/model.go               Model, NewModel
internal/live/run.go                 Deps, MatchFeed, Run
internal/display/x11/addr.go         parseDisplay
internal/display/x11/auth.go         xauth parsing, pickCookie
internal/display/x11/proto.go        request encoders, setup/event decoders
internal/display/x11/draw.go         pure drawing plan (erase + draw)
internal/display/x11/window.go       Window: Open, Show, Done, Close
internal/display/x11/fakeserver_test.go  fake X server shared by x11 tests
internal/cli/cli.go                  + live subcommand
e2e/live_test.go                     black-box live scenarios (+ fake X server copy)
README.md                            + live section
```

Tests sit next to each file as `*_test.go`.

---

### Task 1: Display contract

**Files:** Create `internal/display/display.go` and `internal/display/display_test.go`.

**Interfaces:**
- Produces:
  ```go
  type Dot struct{ X, Y float64 } // 0..1, origin top-left
  type Scene struct { Aspect float64; Dots []Dot; Text string }
  type Display interface {
      Show(Scene) error
      Done() <-chan struct{} // closed on user close, key, or connection loss
      Close() error          // nil after a user close; the cause after a failure
  }
  func Fit(aspect float64, w, h int) (x, y, fw, fh int)
  ```
  `Fit` returns the largest `aspect` box that fits in `w×h`, centred. Values are
  truncated to int, and `fw`/`fh` are at least 1.

- [ ] **Step 1: Write the failing test.** `TestFit`, a table test:
  - `(2, 200, 100)` → `(0, 0, 200, 100)`
  - `(2, 200, 200)` → `(0, 50, 200, 100)`
  - `(1, 300, 100)` → `(100, 0, 100, 100)`
  - `(1.65, 660, 400)` → `(0, 0, 660, 400)`
  - `(2, 0, 0)` → `fw, fh ≥ 1`

- [ ] **Step 2: Run `go test ./internal/display/`.** Expected: FAIL (undefined: `Fit`).

- [ ] **Step 3: Implement** `display.go`.

- [ ] **Step 4: Run `go test ./internal/display/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(display): add backend-neutral scene and display contract`.

---

### Task 2: Raw evdev reader + multitouch decoder

**Files:** Create `internal/touch/raw.go`, `internal/touch/decoder.go`,
`internal/touch/raw_test.go` and `internal/touch/decoder_test.go`.

**Interfaces:**
- Produces:
  ```go
  const (
      EvSyn = 0x00; EvAbs = 0x03
      SynReport = 0; SynDropped = 3
      AbsMTSlot = 0x2f; AbsMTPositionX = 0x35; AbsMTPositionY = 0x36; AbsMTTrackingID = 0x39
  )
  type RawEvent struct{ Type, Code uint16; Value int32 }
  func ReadRaw(r io.Reader, out chan<- RawEvent) error // nil at clean EOF; io.ErrUnexpectedEOF on a partial record
  type Point struct{ X, Y int32 }
  type Frame struct{ Contacts []Point } // ordered by slot number
  type Decoder struct{ /* slot -> {active, x, y}, current slot */ }
  func (d *Decoder) Feed(e RawEvent) (Frame, bool)
  ```

**Record layout:** 24 bytes, little-endian. Bytes 0–15 are the timeval (ignored), then
`type` u16 at 16, `code` u16 at 18, and `value` i32 at 20. Read with `io.ReadFull`.

**Decoder rules:**
- `ABS_MT_SLOT` selects the current slot. The slot starts at 0.
- `ABS_MT_TRACKING_ID`: -1 deactivates the slot; any other value activates it.
- `ABS_MT_POSITION_X/Y` set the slot's x/y.
- `SYN_REPORT` returns the frame of active slots.
- `SYN_DROPPED` resets all slots and returns an empty frame plus `true`. After that,
  events are ignored until the next `SYN_REPORT`, per the kernel docs.
- All other events return `false`.

- [ ] **Step 1: Write the failing tests.** Use a helper `rec(t, typ, code, val) []byte`
  that builds one 24-byte record.
  - `TestReadRaw`: 3 records → the 3 `RawEvent`s, nil error.
  - `TestReadRawPartialRecord`: 1 record + 10 bytes → 1 event,
    `errors.Is(err, io.ErrUnexpectedEOF)`.
  - `TestDecoderFingers`: build sequences for 1, 2 and 3 fingers (slot, tracking id,
    x, y for each, then `SYN_REPORT`). Expect `Frame.Contacts` with 1, 2 and 3 points
    in slot order with exact coordinates.
  - `TestDecoderLift`: 2 fingers, then slot 1 tracking id -1 + `SYN_REPORT` → 1 contact.
  - `TestDecoderSlotReuse`: lift slot 0, then a new tracking id in slot 0 at a new x/y →
    a contact at the new position.
  - `TestDecoderPartialUpdate`: a frame that updates only X of slot 0 keeps the old Y.
  - `TestDecoderSynDropped`: 2 fingers, then `SYN_DROPPED` → empty frame. A following
    `ABS_MT_POSITION_X` (ignored) and `SYN_REPORT` → empty frame.

- [ ] **Step 2: Run `go test ./internal/touch/`.** Expected: FAIL (undefined).

- [ ] **Step 3: Implement** `raw.go` and `decoder.go`.

- [ ] **Step 4: Run `go test -race ./internal/touch/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(touch): decode raw evdev multitouch frames`.

---

### Task 3: Pad range + touch source

**Files:** Create `internal/touch/source.go` and `internal/touch/source_test.go`.

**Interfaces:**
- Consumes: `ReadRaw`, `Decoder`, `Frame` (Task 2).
- Produces:
  ```go
  type Range struct{ MinX, MaxX, MinY, MaxY, ResX, ResY int32 }
  func (r Range) Aspect() float64 // physical w/h using resolution when both > 0, else unit ratio; 0 if degenerate
  const eviocgabsX = 0x80184575; const eviocgabsY = 0x80184576
  func Ranges(f *os.File) (Range, error)
  var ErrDeviceEnded = errors.New("touch device stream ended")
  type Source struct{ Device string; Log *slog.Logger }
  func (s Source) Run(ctx context.Context, ranges chan<- Range, out chan<- Frame) error
  ```

**Ranges:**
- `syscall.Syscall(SYS_IOCTL, f.Fd(), req, uintptr(unsafe.Pointer(&absinfo)))` with
  `absinfo [6]int32`: value, min, max, fuzz, flat, resolution.
- Errno → `fmt.Errorf("EVIOCGABS: %w", errno)`.

**Source.Run:**
1. `os.Open(Device)`. Call `Ranges`. On success send the range once (select on ctx);
   on failure log Warn `"touch range unavailable"`.
2. Start `ReadRaw` into a channel, and feed each event to a `Decoder`. Send every frame
   with a select on ctx.
3. A goroutine closes the file when ctx is done, to unblock the read.
4. Return nil if ctx is done. Otherwise wrap the read result in `ErrDeviceEnded`
   (`fmt.Errorf("%w: %v", ...)` when there's a cause).

- [ ] **Step 1: Write the failing tests:**
  - `TestRangeAspect`:
    - `{0,3000,0,1800,30,30}` → `1.6667` (within 1e-3)
    - `{0,3000,0,1800,30,15}` → `0.8333`
    - `{0,3000,0,1800,0,0}` → `1.6667`
    - the zero `Range` → `0`
  - `TestIoctlNumbers`: assert `eviocgabsX == 0x80184575` and
    `eviocgabsY == 0x80184576`. Also compute
    `(2<<30)|(24<<16)|('E'<<8)|(0x40+code)` and compare, so the constants are derived,
    not typed blindly.
  - `TestRangesENOTTY`: `Ranges` on a temp regular file → `errors.Is(err, syscall.ENOTTY)`.
  - `TestSourceFIFOFramesThenEOF`:
    1. `syscall.Mkfifo` in a temp dir, then open the writer in a goroutine.
    2. Write a 2-finger sequence + `SYN_REPORT`, then close the writer.
    3. `Run` sends no range (ENOTTY), sends 1 frame with 2 contacts, and returns
       `errors.Is(err, ErrDeviceEnded)`.
  - `TestSourceCancelUnblocksRead`: a FIFO with the writer held open and nothing
    written. Cancel ctx → `Run` returns nil within 1s.

- [ ] **Step 2: Run `go test ./internal/touch/`.** Expected: FAIL.

- [ ] **Step 3: Implement** `source.go`. `unsafe` is allowed here only.

- [ ] **Step 4: Run `go test -race ./internal/touch/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(touch): stream frames from the evdev device`.

---

### Task 4: View model

**Files:** Create `internal/live/model.go` and `internal/live/model_test.go`.

**Interfaces:**
- Consumes: `touch.Point`, `touch.Frame`, `touch.Range` (`Aspect()`), and
  `display.Scene`/`Dot`.
- Produces:
  ```go
  type Model struct { /* unexported: contacts, lastMatch, count, rng, hasRange, seen bbox, bound map */ }
  func NewModel(actions map[string]string) Model
  func (m Model) WithFrame(f touch.Frame) Model
  func (m Model) WithMatch(name string) Model
  func (m Model) WithRange(r touch.Range) Model
  func (m Model) Scene() display.Scene
  ```

**Rules:**
- The `With*` methods return a new value. Copy slices; never mutate the receiver's.
- **Text:** see Global Constraints.
- **Normalisation:**
  - With a range: `(x-MinX)/(MaxX-MinX)` and the same for Y, clamped to 0..1.
  - Without one: use the bounding box of every contact seen so far (widened by each
    `WithFrame`). A zero-width axis maps to 0.5.
- **Aspect:** `rng.Aspect()` if there's a range and it's > 0, else `1.65`.

- [ ] **Step 1: Write the failing tests:**
  - `TestModelInitialScene`: `NewModel(nil).Scene()` → `Text "last match: -"`, no
    dots, `Aspect 1.65`.
  - `TestModelMatchText`: with actions `{"swipe3_e": "x"}`:
    - `WithMatch("swipe3_e")` → `"last match: swipe3_e (#1)"`;
    - then `WithMatch("swipe3_n")` → `"last match: swipe3_n (#2) - no action"`.
  - `TestModelWithRange`: range `{0,1000,0,500,10,10}` with frame point `(250, 500)` →
    dot `{0.25, 1.0}`, Aspect 2.0. A point outside the range is clamped to 1.0.
  - `TestModelFallbackBoundingBox`: no range. A frame with `(100,100)` → dot
    `{0.5,0.5}`. A frame with `(100,100),(300,500)` → dots `{0,0}` and `{1,1}`.
  - `TestModelImmutable`: `m2 := m.WithFrame(f)`. Mutating `f.Contacts[0]` afterwards
    changes neither `m.Scene()` nor `m2.Scene()`.

- [ ] **Step 2: Run `go test ./internal/live/`.** Expected: FAIL.

- [ ] **Step 3: Implement** `model.go`.

- [ ] **Step 4: Run `go test ./internal/live/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(live): add pure view model producing scenes`.

---

### Task 5: X11 protocol codec (pure)

**Files:** Create `internal/display/x11/addr.go`, `auth.go` and `proto.go`, with
`*_test.go` for each.

**Interfaces:**
- Produces (all unexported, used by Task 6):
  ```go
  func parseDisplay(s string) (socket string, number string, err error)
  // ":0" / ":0.0" -> "/tmp/.X11-unix/X0","0"; "/abs/x.sock:3" -> "/abs/x.sock","3"; "" or "host:0" -> error
  type xauthEntry struct{ family uint16; address, number, name, data string }
  func parseXauth(b []byte) ([]xauthEntry, error)
  func pickCookie(es []xauthEntry, hostname, number string) (name, data string) // "" ,"" if none
  func encodeSetup(authName, authData string) []byte
  type setupInfo struct{ idBase, idMask, root, white, black uint32; rootDepth uint8; rootVisual uint32 }
  func parseSetup(b []byte) (setupInfo, error) // b = full reply incl. 8-byte header; status 0/2 -> error with reason
  func encodeInternAtom(name string) []byte
  func encodeCreateWindow(wid, parent uint32, w, h uint16, depth uint8, visual, bg, eventMask uint32) []byte
  func encodeChangeProperty(win, prop, typ uint32, format uint8, data []byte) []byte
  func encodeOpenFont(fid uint32, name string) []byte
  func encodeCreateGC(gc, drawable, fg, bg uint32, font uint32) []byte // font 0 = no font value
  func encodeMapWindow(win uint32) []byte
  func encodePolyFillRectangle(d, gc uint32, rs []rect) []byte
  func encodePolyFillArc(d, gc uint32, as []rect) []byte // full circles: angle1 0, angle2 360*64
  func encodeImageText8(d, gc uint32, x, y int16, s string) []byte // s truncated to 255 bytes
  type rect struct{ x, y int16; w, h uint16 }
  type event struct{ kind uint8; width, height uint16; atom uint32; errCode, errMajor uint8 }
  func decodeEvent(b [32]byte) event // kind = b[0]&0x7f
  ```

**Wire facts** (little-endian, every request padded to 4 bytes, and the length field is
in 4-byte units including the header):

| Request | Opcode | Body after `[op, data, len u16]` |
|---|---|---|
| Setup | n/a | `'l',0, major u16=11, minor u16=0, nameLen u16, dataLen u16, 0 u16`, name pad4, data pad4 |
| InternAtom | 16 | data=0 (only-if-exists false), `nameLen u16, 0 u16`, name pad4. Reply: atom u32 at offset 8 |
| CreateWindow | 1 | data=depth; `wid, parent, x i16=0, y i16=0, w, h, border u16=0, class u16=1, visual, mask=0x802 (BackPixel\|EventMask), bg, eventMask` |
| ChangeProperty | 18 | data=0 (Replace); `win, prop, type, format u8, 3 pad, n u32 (units of format)`, data pad4 |
| OpenFont | 45 | `fid, nameLen u16, 0 u16`, name pad4 |
| CreateGC | 55 | `gc, drawable, mask, values` with Foreground 0x4, Background 0x8, Font 0x4000 in bit order |
| MapWindow | 8 | `win` |
| PolyFillRectangle | 70 | `drawable, gc`, then rects of 8 bytes |
| PolyFillArc | 71 | `drawable, gc`, then arcs of 12 bytes |
| ImageText8 | 76 | data=len(s); `drawable, gc, x i16, y i16`, s pad4 |

- **Setup reply layout:**
  - Header: `status u8, reasonLen u8, major u16, minor u16, extraLen u16` (4-byte
    units).
  - On success, starting at offset 8: `release u32, idBase u32, idMask u32,
    motionBuf u32, vendorLen u16, maxReq u16, nScreens u8, nFormats u8`, then 6
    bytes, then 4 pad.
  - Then vendor (pad4), then `nFormats×8` bytes.
  - Then the first screen: `root u32, colormap u32, white u32, black u32, inputMask u32,
    wpx u16, hpx u16, wmm u16, hmm u16, minMaps u16, maxMaps u16, rootVisual u32,
    backingStores u8, saveUnders u8, rootDepth u8, nDepths u8`.
- **Event kinds:**
  - 0 = error: `errCode` b[1], `errMajor` b[10];
  - 1 = reply;
  - 2 = KeyPress;
  - 12 = Expose;
  - 22 = ConfigureNotify: width b[20:22], height b[22:24];
  - 33 = ClientMessage: data atom b[12:16].
- **Event mask:** KeyPress `1<<0`, Exposure `1<<15`, StructureNotify `1<<17`.
- **Predefined atoms:** ATOM=4, STRING=31, WM_NAME=39, WM_CLASS=67.
- **Xauthority record:** `family u16 BE`, then 4 × (`len u16 BE` + bytes): address,
  number, name, data.
  - `pickCookie` order:
    1. family 256 (Local) with address == hostname and number == display number;
    2. then any entry with number == display number;
    3. otherwise none.
  - It only accepts the name `MIT-MAGIC-COOKIE-1`.

- [ ] **Step 1: Write the failing tests:**
  - `TestParseDisplay`, a table test over the cases in the signature comment.
  - `TestParseXauthAndPickCookie`: build a 2-entry file (Local/`myhost`/`0`, and
    family 0/`10.0.0.1`/`1`). Expect `pickCookie(…, "myhost", "0")` →
    `("MIT-MAGIC-COOKIE-1", <16 bytes>)`, and for display number `"1"` → the second
    entry.
  - `TestPickCookieNoMatch` (Review Focus 4): display `"7"` → `""`, `""`.
  - `TestParseXauthTruncated`: a file cut mid-record → error.
  - `TestEncodeSetup`: `"MIT-MAGIC-COOKIE-1"` + 16 bytes → total length
    `12 + 20 + 16 = 48`. The first byte is `'l'`; bytes 2–3 hold `11`.
  - `TestEncoders`, golden bytes for each request:
    - for `encodeMapWindow(0x00200001)`, exactly
      `08 00 02 00 01 00 20 00`;
    - for the others, check the length field `== len(bytes)/4`, `len%4 == 0`, and the
      opcode byte.
    - `encodeImageText8` with 300 chars → `data` byte 255.
  - `TestParseSetup`: build a minimal success reply with a test helper `buildSetupReply(info setupInfo) []byte` (vendor `"test"`, 1 format, 1
    screen) → the expected `setupInfo`. Status 0 with reason `"No protocol specified"`
    → an error containing that reason.
  - `TestDecodeEvent`: 32-byte samples for each kind listed above.

- [ ] **Step 2: Run `go test ./internal/display/x11/`.** Expected: FAIL.

- [ ] **Step 3: Implement** `addr.go`, `auth.go` and `proto.go`.

- [ ] **Step 4: Run `go test ./internal/display/x11/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(x11): add pure X11 wire codec and xauth parsing`.

---

### Task 6: X11 window backend

**Files:** Create `internal/display/x11/draw.go`, `internal/display/x11/window.go`,
`draw_test.go`, `window_test.go` and `fakeserver_test.go`.

**Interfaces:**
- Consumes: the Task 5 codec, and `display.Scene` / `display.Fit` (Task 1).
- Produces:
  ```go
  type Window struct{ /* conn, ids, size, last scene, drawn dot rects, mu, done chan, err */ }
  func Open(displayEnv, xauthPath, title string) (*Window, error) // *Window implements display.Display
  // draw.go (pure):
  type drawPlan struct{ clearAll bool; erase []rect; dots []rect; text string; textX, textY int16; textErase rect }
  func planDraw(prevDots []rect, s display.Scene, w, h int, full bool) drawPlan
  ```

**Open:**
1. Parse `DISPLAY` with `parseDisplay`. Read xauth (a missing file → empty auth), then
   `pickCookie(os.Hostname())`.
2. Dial `unix`, send setup, and read the 8-byte header plus `extraLen*4` bytes, then
   `parseSetup`.
3. Allocate ids as `idBase | (n & idMask)`, with n = 1, 2, 3, 4 for the window, font,
   white GC and black GC.
4. Synchronously `InternAtom` `WM_PROTOCOLS` and `WM_DELETE_WINDOW`, reading the
   32-byte replies.
5. `CreateWindow` at 660×400 with bg black, the mask from Task 5 and root depth/visual.
   Then `ChangeProperty`:
   - `WM_NAME` = title (STRING, 8);
   - `WM_CLASS` = `"tpswipe\x00tpswipe\x00"` (STRING, 8);
   - `WM_PROTOCOLS` = `[WM_DELETE_WINDOW]` (ATOM, 32).
6. `OpenFont "fixed"`. Create a white GC (fg white, bg black, font) and a black GC
   (fg black). `MapWindow`.
7. Start a reader goroutine:
   - Expose or ConfigureNotify (size update): redraw with `full=true`.
   - KeyPress, or a ClientMessage whose atom is WM_DELETE_WINDOW: close `done`, no
     error.
   - An error packet: store `fmt.Errorf("X error %d on request %d", …)` and close
     `done`.
   - A read error or EOF: store `"X connection lost: …"` and close `done`.

**Show:** store the scene, then under the mutex call `planDraw(prevDots, s, w, h, false)`
and write the requests:
- `clearAll` → fill the window with the black GC;
- erase old dots and the text box (black GC);
- `PolyFillArc` the dots (white GC);
- `ImageText8` the text.

After `done`, `Show` returns the stored error, or nil.

**Close:** close the connection once, and return the stored error (nil for a user
close).

**planDraw:**
- The area comes from `display.Fit(s.Aspect, w, h)`. Radius is
  `max(2, int(0.015*min(fw, fh)))`.
- Each dot is the box `(x+X*fw-r, y+Y*fh-r, 2r, 2r)`.
- `erase` = `prevDots` (empty when `full`, because `clearAll` covers it).
- Text goes at `(8, h-8)`, and `textErase` = `(0, h-20, w, 20)`.

- [ ] **Step 1: Write the failing tests.** `fakeserver_test.go` provides
  `newFakeServer(t) (socketPath string, srv *fakeServer)`. The fake server:
  - accepts one connection and reads the setup;
  - replies with a minimal success setup, built with the `buildSetupReply` helper that Task 5 defines in `proto_test.go` (same package);
  - answers InternAtom with atoms 100, 101, …;
  - records every request as `(opcode, body)`;
  - exposes `Requests() []req` and `Send(event [32]byte)`, and closes on cleanup.

  Tests:
  - `TestPlanDrawDots`: a 1.65 scene in 660×400 with dot `{0.5,0.5}` → one rect
    centred at (330,200), radius `int(0.015*400) = 6`.
  - `TestPlanDrawErasesPrevious`: `prevDots` are carried into `erase` when not full, and
    `clearAll` is set when full.
  - `TestOpenSendsWindowSetup`: `Open("<sock>:0", "", "tpswipe")`. Requests contain, in
    order, opcodes 16, 16, 1, 18, 18, 18, 45, 55, 55, 8. The `WM_CLASS` body contains
    `tpswipe\x00tpswipe\x00`.
  - `TestWindowShowDrawsDotsAndText`: `Show` with 2 dots and text `"last match: -"` →
    one opcode-71 request with 2 arcs, and an opcode-76 request whose body contains the
    text.
  - `TestWindowConfigureNotifyRedrawsAtNewSize` (Review Focus 1): `Show` a dot, then
    `Send` ConfigureNotify 800×300. A full-window opcode-70 fill (w=800, h=300) follows,
    then opcode 71 again.
  - `TestWindowKeyPressClosesWithoutError`: `Send` KeyPress → `Done()` closes within 1s,
    and `Close()` returns nil.
  - `TestWindowDeleteMessageCloses`: a ClientMessage with atom 101
    (`WM_DELETE_WINDOW`) → `Done()` closes, and `Close()` returns nil.
  - `TestWindowConnectionLostReportsError` (Review Focus 2): the server closes the
    connection → `Done()` closes, and `Close()` returns an error containing
    `connection lost`.
  - `TestWindowXErrorIsFatal` (Review Focus 5): `Send` an error packet (code 8, major
    71) → `Close()` error contains `X error 8 on request 71`.
  - `TestOpenWithoutXauthority` (Review Focus 4): xauth path `/nonexistent` → `Open`
    succeeds, and the server saw an empty auth name.
  - `TestOpenNoServer`: a socket path that doesn't exist → error.

- [ ] **Step 2: Run `go test -race ./internal/display/x11/`.** Expected: FAIL.

- [ ] **Step 3: Implement** `draw.go` and `window.go`.

- [ ] **Step 4: Run `go test -race ./internal/display/x11/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(x11): add X11 window backend for the live display`.

---

### Task 7: Live runner

**Files:** Create `internal/live/run.go` and `internal/live/run_test.go`.

**Interfaces:**
- Consumes:
  - `Model` (Task 4), `display.Display` (Task 1), and `touch.Range` / `touch.Frame`;
  - `controller.Run` and `controller.Source`, `matcher.New`, `config.Config`;
  - `input.CheckAvailability`, `input.Command`, `touch.Source`.
- Produces:
  ```go
  type TouchSource interface {
      Run(ctx context.Context, ranges chan<- touch.Range, out chan<- touch.Frame) error
  }
  type Deps struct {
      Check   func(libinputPath, device string) error
      Touch   TouchSource
      Matches controller.Source
      Display func() (display.Display, error)
  }
  type MatchFeed chan string             // Dispatch sends without blocking; drops with no log when full (cap 16)
  func (f MatchFeed) Dispatch(name string)
  const showInterval = 16 * time.Millisecond
  func Run(ctx context.Context, cfg config.Config, log *slog.Logger, deps Deps) error
  ```
  Nil `Check`, `Touch` or `Matches` → the real ones from `cfg`. `Display` is required:
  the CLI injects the X11 factory, so `live` doesn't import x11.

**Run:**
1. `signal.NotifyContext` (SIGINT, SIGTERM), then `Check` → `"input unavailable: %w"`.
2. Open the display, `defer Close`. Start the touch source and
   `controller.Run(ctx, Matches, matcher.New(cfg.MinDistance), feed, log)` in
   goroutines, each reporting its error on a channel when it ends.
3. Loop with `select` over ranges, frames, the feed, `Done()`, the source errors, a
   throttle timer, and ctx:
   - Fold each value into the model and mark it dirty. Show immediately if
     `showInterval` has passed since the last `Show`; otherwise arm the timer for the
     remainder.
   - `Show` error → return it.
4. **Exits:**
   - ctx done → nil;
   - `Done()` → `Close()`'s error (nil for a user close);
   - a source ending → its error (non-nil). For a matches-source error,
     `input.ErrStreamEnded` stays wrapped.
5. Cancel the inner context and wait for both goroutines before returning.

- [ ] **Step 1: Write the failing tests.** Use fakes:
  - a `fakeDisplay` that records scenes under a mutex, has an optional Show delay, and
    exposes `done` and a close error;
  - a `fakeTouch` that sends a scripted range and frames, then blocks or returns an
    error;
  - the controller test's `fakeSource` pattern for matches.

  Tests:
  - `TestRunDotsFollowFrames`: one frame with 2 contacts → eventually the last scene
    has 2 dots. Close `done` → `Run` returns nil.
  - `TestRunTextFollowsMatches`: the match source sends an E swipe (BEGIN, UPDATE
    dx=150, END), and cfg.Actions has `swipe3_e` → eventually the text is
    `last match: swipe3_e (#1)`.
  - `TestRunCancelReturnsNil`: cancel ctx → nil within 1s.
  - `TestRunTouchEndedReturnsError`: the touch source returns `touch.ErrDeviceEnded` →
    `errors.Is(err, touch.ErrDeviceEnded)`.
  - `TestRunMatchesEndedReturnsError`: the source returns `input.ErrStreamEnded` →
    `errors.Is(err, input.ErrStreamEnded)`.
  - `TestRunDisplayFailureReturnsError` (Review Focus 2): the display closes `done`
    with a close error `"X connection lost"` → `Run` returns that error.
  - `TestRunSlowDisplayShowsLatestFrame` (Review Focus 3):
    1. The display's Show sleeps 30ms.
    2. The touch source sends 500 frames whose single contact X goes from 0 to 499.
    3. Within 2s the last scene shows X = 499 normalised (dot `X == 1`).
    4. The source never blocks for more than 100ms per send (assert the total send time
       is under 1s).
  - `TestRunThrottle`: 50 frames sent back to back → at most `elapsed/16ms + 2` Show
    calls, and the final scene matches the last frame.
  - `TestRunCheckFailure`: `Check` errors → `"input unavailable"`, and the display
    factory is never called.

- [ ] **Step 2: Run `go test -race ./internal/live/`.** Expected: FAIL.

- [ ] **Step 3: Implement** `run.go`.

- [ ] **Step 4: Run `go test -race ./internal/live/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(live): wire touch, matches and display in one loop`.

---

### Task 8: CLI `live` subcommand

**Files:** Modify `internal/cli/cli.go` (add `live` beside `serve`/`check`, and update
the usage text) and `internal/cli/cli_test.go`.

**Interfaces:**
- Consumes: `live.Run` and `live.Deps` (Task 7), and `x11.Open` (Task 6).
- Produces: `tpswipe live [--config PATH] [-v]`.

**Behaviour:**
- After loading the config (exit 2 on error), check `os.Getenv("DISPLAY")`. If it's
  empty, print `DISPLAY is not set` and exit 2.
- The xauth path is `$XAUTHORITY`, else `$HOME/.Xauthority`.
- Run `live.Run(context.Background(), cfg, logger, live.Deps{Display: func() (display.Display, error) { return x11.Open(disp, xauth, "tpswipe") }})`:
  - nil → 0;
  - error → log Error and return 1.
- Usage line: `live    [--config PATH] [-v]   show touches and matches in a window`.

- [ ] **Step 1: Write the failing tests:**
  - `TestRunLiveNoDisplay`: a valid config, with `t.Setenv("DISPLAY", "")` → 2, and
    stderr contains `DISPLAY is not set`.
  - `TestRunLiveInvalidConfig`: `{}` → 2.
  - `TestRunUsageMentionsLive`: `[]` → stderr contains `live`.

- [ ] **Step 2: Run `go test ./internal/cli/`.** Expected: FAIL (`unknown command
  "live"`).

- [ ] **Step 3: Implement** the changes in `cli.go`.

- [ ] **Step 4: Run `go test ./internal/cli/`.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(cli): add live subcommand`.

---

### Task 9: End-to-end + README

**Files:** Create `e2e/live_test.go`. Modify `README.md`.

**Interfaces:**
- Consumes: the built binary (built by `TestMain` in `e2e/e2e_test.go`), and the
  existing `setup()` / `env` helpers and fake libinput (`TPSWIPE_HOLD=<pidfile>` holds
  the stream open).
- The e2e package can't import `x11` test helpers. Add a minimal fake X server inside
  `e2e/live_test.go`: setup reply, InternAtom replies, and opcode recording. It
  duplicates about 60 lines of the x11 test server, and that duplication is accepted
  (black-box boundary).

- [ ] **Step 1: Write the failing tests:**
  - `TestLiveShowsDotsAndFinalMatch`:
    1. Make a FIFO device and start the fake X server at `<tmp>/x.sock`.
    2. Write a config with `device` = the FIFO and actions for all 4 swipes.
    3. Start `tpswipe live --config …` with `DISPLAY=<tmp>/x.sock:0`,
       `TPSWIPE_HOLD=<tmp>/pid` and the fixture `host-capture.txt`.
    4. Open the FIFO writer and write a synthetic 3-finger frame (build its records as
       in Task 2's tests); keep it open.
    5. Wait up to 5s for an opcode-71 request, and an opcode-76 request containing
       `swipe3_w (#4)`.
    6. Send SIGTERM → exit 0 within 5s.
  - `TestLiveDeviceGoneExits1`: as above, but close the FIFO writer after the frame →
    exit 1 within 5s.
  - `TestLiveNoDisplay`: `DISPLAY=` → exit 2.
- [ ] **Step 2: Run `go test -race ./e2e/`.** Expected: PASS. A failure here is a wiring
  bug: fix it in the owning package and add a unit test there.
- [ ] **Step 3: Update `README.md`.** Add a "Live display" section covering:
  - the purpose;
  - the `tpswipe live` usage and its exit codes;
  - that it reads the device directly (same udev rule) and never runs actions;
  - the i3 rule `for_window [class="tpswipe"] floating enable`;
  - a manual check list: black window, dots follow fingers, the text updates, any key
    closes it, and `serve` keeps working meanwhile.
- [ ] **Step 4: Final verification.** Run
  `mise run lint && mise run test && VERSION=0.2.0 mise run package && go list -m all`.
  Expected:
  - lint is silent;
  - all packages are `ok`;
  - `ldd dist/tpswipe` → `not a dynamic executable`;
  - `go list -m all` prints only `tpswipe`.
- [ ] **Step 5: Commit** in two commits: `test(e2e): cover live display end to end`, then
  `docs: document live display`.
