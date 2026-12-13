# tpswipe 4-finger swipes - design (short)

Date: 2026-12-13
Status: approved 2026-12-13
Base spec: `superpowers/specs/2026-12-13-tpswipe-design.md`

## Intent

Let 4-finger swipes in the four directions (N/E/S/W) trigger their own actions,
alongside the existing 3-finger swipes. On i3, nothing else uses 4-finger swipes.

## Goals / non-goals

- **Goals:**
  - `swipe4_n|e|s|w` are configurable and run like the `swipe3_*` actions.
  - `live` shows them with no extra work: the match name already carries the
    finger count.
- **Non-goals:**
  - 2-finger swipes, which libinput reports as scrolling;
  - 5 or more fingers;
  - a separate `min_distance` per finger count.
- **Anti-goal:** 2-finger scrolling must never trigger an action.

## Approach (the one sensible way)

libinput already reports the finger count on every `GESTURE_SWIPE_*` line. Only
two places hard-code 3:
- **Matcher:** accept a swipe whose finger count is 3 or 4. Any other count
  stays a non-match, with reason `fingers=N`. `Match.Fingers` carries the real
  count, so `Name()` gives `swipe4_e`.
- **Config:** the valid action keys become `swipe3_*` and `swipe4_*`. Validation
  messages list all 8 keys.

The same `min_distance` applies to both counts. The parser, controller, actions
and `live` need no changes.

## Testing

- **Matcher:**
  - all four directions with 4 fingers;
  - 5 fingers → `fingers=5`;
  - 2 fingers still rejected.
- **Config:** `swipe4_*` accepted; `swipe5_n` rejected.
- **Real capture:** a 4-finger recording from the host,
  `testdata/host-capture-4f.txt`, gives the four expected matches in the matcher
  and e2e tests.
  - If the user hasn't provided it when Task 1 starts, the builder makes a
    hand-made fixture in the same line format and records that in the plan.
    A real capture replaces it later.
- **Docs:** the README config table, the example and the intro mention 4-finger
  swipes.
