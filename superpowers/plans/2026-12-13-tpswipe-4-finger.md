# tpswipe 4-finger swipes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make 4-finger N/E/S/W swipes match and run their own `swipe4_*`
actions, alongside the 3-finger ones.

**Architecture:** Only two places hard-code 3 fingers: the matcher and the
config's allowed action keys. Widen both. The parser, controller, actions and
`live` already carry the finger count through.

**Tech Stack:** Go 1.27.2 stdlib, mise tasks.

**Spec:** `superpowers/specs/2026-12-13-tpswipe-4-finger-design.md`

## Global Constraints

- Accepted finger counts: exactly **3 and 4**. Any other count is a non-match
  with reason `fingers=N`.
- Action keys: `swipe3_n`, `swipe3_e`, `swipe3_s`, `swipe3_w`, `swipe4_n`,
  `swipe4_e`, `swipe4_s`, `swipe4_w`, in that order in error messages.
- One `min_distance` applies to every finger count.
- No third-party modules.
- Commit after each task. Messages end with the Co-Authored-By line for the
  model that wrote the commit.

## Review Focus

1. **A swipe whose finger count changes mid-gesture** (libinput ends the 3-finger
   swipe and begins a 4-finger one). Each swipe is judged by its own BEGIN finger
   count. Covered in Task 1: `TestFeedFingerCountFromBegin`.
2. **A config that binds only `swipe4_*` keys.** It is valid, and 3-finger swipes
   then log "no action bound". Covered in Task 1: `TestParseOnlyFourFingerActions`.
3. **2-finger swipes stay ignored** (the anti-goal). Covered in Task 1: the
   `fingers=2` case.

---

### Task 1: Matcher + config accept 4 fingers

**Files:** Modify `internal/matcher/matcher.go`, `internal/matcher/matcher_test.go`,
`internal/config/config.go` and `internal/config/config_test.go`.

**Interfaces:**
- Produces: `Match{Fingers: 3|4, Direction}`, and `Match.Name()` gives
  `swipe4_e` etc. `matcher.New(minDistance float64) *Matcher` and
  `Feed(input.Event) (Match, bool, string)` are unchanged.

- [ ] **Step 1: Write the failing tests:**
  - **Matcher:**
    - `TestFeedFourFingerDirections`: use the existing `swipe(fingers, dx, dy,
      cancelled)` helper with fingers=4 and the four direction totals from
      `TestFeedDirections`. Expect `swipe4_n`, `swipe4_e`, `swipe4_s` and
      `swipe4_w`.
    - Extend `TestFeedNoMatch` with `{"five fingers", swipe(5, 0, -200, false),
      "fingers=5"}`, and keep the existing `fingers=2` case.
    - `TestFeedFingerCountFromBegin`: feed BEGIN fingers=3, UPDATE dy=-200,
      BEGIN fingers=4, UPDATE dx=150, END fingers=4. Expect exactly
      `[swipe4_e]`.
  - **Config:**
    - `TestParseFourFingerActions`: a config binding all 8 keys parses, and
      `Actions` has 8 entries.
    - `TestParseOnlyFourFingerActions`: `{"device":"/d","actions":{"swipe4_n":"true"}}`
      is valid.
    - Extend `TestParseInvalid`: `swipe5_n` → `unknown action "swipe5_n"`. The
      error text also contains `swipe4_w`, proving the valid-key list was
      updated.
- [ ] **Step 2: Run `go test ./internal/matcher/ ./internal/config/`.** Expected:
  FAIL. The 4-finger cases get no match, with `fingers=4`.
- [ ] **Step 3: Implement.**
  - **Matcher:**
    - Replace `const fingers = 3` with an accepted set (3 and 4).
    - The END check becomes "fingers not accepted → `fingers=N`".
    - The match uses `m.fingers`.
    - Update the comments: package doc, `New`'s doc ("3- and 4-finger swipes"),
      and the `Name` example.
  - **Config:** `actionKeys` lists the 8 keys in the Global Constraints order.
- [ ] **Step 4: Run `go test -race ./internal/matcher/ ./internal/config/`.**
  Expected: PASS. Then `mise run lint && mise run test` → all ok.
- [ ] **Step 5: Commit** `feat: support 4-finger swipes`.

---

### Task 2: Real-capture fixture, end-to-end test, README

**Files:**
- Create `testdata/host-capture-4f.txt`.
- Modify `internal/matcher/matcher_test.go`, `e2e/e2e_test.go` and `README.md`.

**Interfaces:**
- Consumes: the Task 1 behavior, plus the e2e `setup` / `env.run` / `actionsRun`
  helpers.

- [ ] **Step 1: Fixture.** If the user has saved `testdata/host-capture-4f.txt`
  (a real 4-finger N, E, S, W recording), use it as is. Otherwise write a
  hand-made fixture in the exact host format:
  - a tab after the timestamp;
  - unaccelerated deltas in parentheses;
  - a `-event4 DEVICE_ADDED` header line;
  - four 4-finger swipes in the order N, E, S, W, each BEGIN, several UPDATEs and
    END, with totals of at least 150 units;
  - a few `POINTER_MOTION` noise lines.

  Record in the commit message whether the fixture is real or hand-made.
- [ ] **Step 2: Write the tests:**
  - `TestFeedHostCapture4f` (matcher_test.go): parse the fixture with
    `input.ParseLine` and feed `New(50)` → exactly
    `[swipe4_n swipe4_e swipe4_s swipe4_w]`.
  - `TestServeFourFingerCapture` (e2e_test.go): the default `setup` config binds
    only `swipe3_*`. Pass a config binding all 8 keys, each one echoing its name
    to `outFile`. `serve` exits 1 when the stream ends, and the actions run are
    `[swipe4_n swipe4_e swipe4_s swipe4_w]`.
- [ ] **Step 3: Run `go test -race ./internal/matcher/ ./e2e/`.** Expected: PASS.
  If a real capture yields different matches, investigate before changing any
  expectation. Real data might show, for example, that 4-finger swipes on this
  pad report differently. Report it.
- [ ] **Step 4: Update the README:**
  - the intro says "3- or 4-finger swipe";
  - the config field table lists the 8 keys;
  - add one `swipe4_*` line to the example config;
  - the live display manual check says "3- or 4-finger swipe".
- [ ] **Step 5: Final verification.** Run `mise run lint && mise run test` → all
  ok.
- [ ] **Step 6: Commit** in two commits: `test: cover 4-finger swipes with a
  capture fixture`, then `docs: document 4-finger swipes`.
