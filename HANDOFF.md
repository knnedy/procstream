# Handoff

## Where we are

- Branch `rework/tui-native`. Scope: TUI-only v0.3 (see CLAUDE.md).
- v0.2.1 is released from `main`: localhost by default, origin checks, `procstream update`.
- Step 0 (baseline and design direction) is in progress. The user chose the mix
  ("flight deck"); refined prototype shown in live, rewind and kill states.
  Waiting on the user's OK on it before DESIGN.md is written.

## Step 0 findings (2026-12-19)

### Versions

- Go 1.27.1 (go.mod and local toolchain).
- Bubble Tea v2.4.1, Lip Gloss v2.1.1, Bubbles v2.2.2: stable, import paths `charm.land/{bubbletea,lipgloss,bubbles}/v2`.
- Bubble Tea v2 does colour downsampling itself; Lip Gloss v2 always emits full colour.
- VHS v0.12.2 needs ttyd and ffmpeg; this machine has ffmpeg only, so ttyd came from its GitHub release.

### Baseline: v0.2.1 self-overhead

- Idle, no browser connected, 30 s on an i5-4210U with ~310 processes under heavy load:
  **34.7% of one core, 13.6 MiB RSS**. Memory is fine; CPU is the problem to fix
  (full process scan + per-process user lookup + JSON every 500 ms even with no clients).

### Design research

- References captured with VHS at 80x24 and 160x48: btop 1.4.8, bottom 0.15.0, htop 3.4.1.
- btop: rich but noisy, dotted braille graphs, cramped at 80x24.
- bottom: clean but sparse thin-dot graphs, colours without meaning.
- htop: dense, dated look, no history.
- Lessons kept for ProcStream:
  - Solid eighth-block area charts beat braille: braille cells render as separate dots in most fonts.
  - Colour the charts by height (cool low, warm high), not by value per column, which looks blotchy.
  - Selected row must be styled as one segment, or inner ANSI resets break the background.
  - Meter tracks need a background colour, not `▁`, which reads as underscores.
  - Idle sparkline values render blank, not as flat lines.

### Directions shown to the user

- A Calm (no boxes), B Panels (refined btop), C Timeline (shared time axis built for rewind).
- Comparison page: https://claude.ai/artifact/LFVWZ8AYftFUdqmf4qfeXg
- Chosen: C's layout + A's restraint + B's titled frames for overlays only ("flight deck").
- Flight deck adds: per-core heat strip (half blocks, 2 cores per row), stacked memory
  (used + cache via fg/bg), mirrored net/disk (reverse video for downward fills), dimming
  after the rewind cursor, amber mode rule, minute ticks, grouped processes with a count,
  overlays that dim the screen behind them, self CPU/RAM in the footer.
- Prototype lives in the session scratchpad only (proto/*.go); rebuild from these notes if lost.

## Next

1. User approves the flight deck, then write DESIGN.md (palette, glyphs, layouts, motion) for approval.
2. Step 1: engine (collector interface, bug fixes, tiered sampling, ring buffer), remove web.

## Constraints to remember

- v0.3 release assets must keep `procstream_<ver>_linux_<arch>.tar.gz` + `checksums.txt`,
  or v0.2.1's `procstream update` can't find them.
- Distribution must cost $0 (unsigned); reuse nexusql's packaging.
- GitHub Actions in ci.yaml/release.yaml target Node 20 (deprecated); bump action versions with v0.3.
