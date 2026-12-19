# Handoff

## Where we are

- Branch `rework/tui-native`. Scope: TUI-only v0.3 (see CLAUDE.md).
- v0.2.1 is released from `main`: localhost by default, origin checks, `procstream update`.
- Step 0 done: DESIGN.md approved (flight deck; kill on `x`, grouping on `a`).
- Step 1 (engine) in progress. Plan, in order:
  1. [x] remove web dashboard, HTTP server, Next.js (binary prints one text sample for now)
  2. [x] metric.Value (number or "unavailable, because")
  3. [x] Collector interface + fake
  4. [x] gopsutil system collector
  5. [x] process collector (Linux /proc fast path, cached usernames)
     bench on i5-4210U, 321 procs: Processes 9.4 ms, System 3.9 ms (6.5k allocs, trim later) ≈ 0.9% core at 2s/1s
  6. [x] engine sampler (1s system, 2s processes, rates from elapsed time)
     checked against top: same order, per-process CPU within a few points
  7. [x] history ring buffer (30 min) + start/exit events + gaps
     compact rows (16 B/process/snapshot, details stored once): 30 min x 320 procs = 6.4 MiB
  8. [x] subscribers, pause when unwatched, self CPU/RAM
     Run samples only what subscribers want; nothing with no subscribers; 5x slower when idle
  9. [x] procctl: safe kill (pid+start time check), Windows terminate
     Linux pins the target with a pidfd before the identity check; macOS/BSD check then kill (tiny race, documented); Windows holds the process handle. Tree uses PPID+start, not killpg
  10. [x] CI on linux/macos/windows, bump actions (Node 20 warning)
      actions bumped to checkout v7, setup-go v7, goreleaser-action v7 (Node 24). Matrix NOT run yet: branch not pushed. Locally: 6 cgo-free targets build, tests compile for darwin+windows
  11. [x] measure against the 34.7% baseline
      i5-4210U, 326 procs, load ~3, full 30 min history, 60 s steady state: 1.40% of one core (was 34.7%), RSS 23.8 MiB (was 13.6, no history then). Rerun: PROCSTREAM_FOOTPRINT=1 go test -run Footprint -v ./internal/engine/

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

## Step 2 plan: the TUI (approved)

One commit each; build and tests pass before every commit. Packages: internal/theme, internal/tui.

1. [x] theme: DESIGN.md tokens (dark, light, explicit 16-colour column), NO_COLOR/--color,
   background detection, 62% dim blend, gradients, ASCII fallback for non-UTF-8 locales.
2. [x] draw primitives (ported from the prototype): area chart, downward fill, heat strip,
   stacked memory, meter, sparkline, unit formatting. Golden tests per primitive.
   Cell canvas, not per-cell lipgloss: full 160x48 frame 0.81 ms (cached SGR, 64-step ramps).
3. [x] app skeleton: Bubble Tea v2 model on engine.Subscribe, size classes, "needs 80x24"
   screen, focus -> engine.SetIdle, quit. Piped output prints the text summary instead.
4. [x] live flight deck: header, mode rule, lanes, events row, axis, footer with own usage.
   REVIEW: VHS screenshots (80x24, 160x48) next to btop, before going on.
   Screenshots come from a replayed recording (opt-in TestRecord / TestShot), never live
   waits: the laptop has 12 GB shared with browsers. Recordings hold real cmdlines: keep
   them in the scratchpad, never in the repo or README.
5. [x] process table: grouping (a), tree (t), sort (s/S), selection by pid+start, CPU and
   user colours, history column, filter (/), exited rows. REVIEW: screenshots.
   Redesign (approved 2026-12-19, mockups https://claude.ai/artifact/MhwiCkVoihyQcs12NU49Vi):
   the flight deck's unlabelled lanes and heat strip confused; replaced by titled tiles with
   big numbers, one switchable chart with core bars, process + details panels, history bar.
   R1. [x] palette (one hue per metric), DESIGN.md rewrite. Panels later lost their fills:
       everything sits on the terminal's own background (no colour seam).
   R2. [x] draw pieces: panels with titles, 3x5 big digits, keycaps, vertical core bars.
   R3+R4. [x] main screen built from the Main board: tiles, big chart 1-4, core bars, process
       and details panels, activity feed, history bar. Wide from 120x30 (maximized laptop
       terminal), big chart shrinks to fit. Key bar lists only keys that work; q quit pinned.
       Checked dark, light, 16-colour and no-colour. Review renders: TestShot + a scratchpad
       Chrome renderer (VHS only at the end, for README).
   G. [x] collector gaps: process state in details (Linux; macOS/Windows n/a: macOS needs a
       ps per process, Windows has none); per-interface network, tile names the busiest.
   R5. [x] what's wrong line (counts a process family: "cargo and 6 children"), leak watch,
       details overlay on 80x24. REVIEW.
6. [x] rewind: [ ] { }, freeze (p), spike jump (n N), marks (m '), compare (c), amber cursor on
   chart and history bar, tiles/table/details at the cursor moment, mouse scrub.
7. overlays: [x] kill (typed "yes" for risky targets, tagged with space), [x] signal and renice
   (adds procctl.Renice), [x] filter syntax (cpu>50 user:root), [x] follow (f), [x] copy (y, OSC 52 with
   wl-copy/xclip/pbcopy/clip fallback), [x] ports and open files (o; :port lookup built, opens from the palette), [x] help, [x] command palette (with :port, go, pid).
8. new readings, collector first: [x] temperatures, [x] battery, [x] per-process disk I/O, [x] Linux
   service/container per process. Each per OS or reported unavailable.
   Decided 2026-12-20: per-process I/O is always sampled (~3 ms per 2 s scan) so rewind keeps it;
   cancelled writes are taken off on Linux; Windows shows I/O/s and names no disk culprit.
9. [x] motion (--no-motion option ready; the flag comes with item 10): 150 ms ease-out on big numbers and meters, max 30 fps, no redraw when nothing
   changed, --no-motion.
10. [x] flags and commands: --interval --theme --color --filter --sort --tree --pid --history
    --no-mouse --no-motion, and `doctor`. uninstall and launchers move to Step 3.
11. [x] verification (Ptyxis check passed 2026-12-20): teatest goldens per size class; VHS for dark, light, 256, 16, NO_COLOR at
    both sizes; real-terminal check in Ptyxis; footprint retest (budget under 2% of a core).

Release: the TUI ships as v0.3.0 (1.0 only after real use and all-OS checks).

Order (agreed 2026-12-19, step by step, review after each): G, R5, 6 rewind, 7 overlays
(kill), 8 readings, 9-11, then Step 3.

Decisions (2026-12-19):
- Grouping stays by name; tree (t) shows families. The Main board's "cargo 7" is not built.
- Details: add process state; no description (no honest source).
- macOS: lsof (ports) and pmset (battery) are OK, on demand, 2 s timeout, else unavailable.
- Kill: a group kills all members; SIGTERM, then SIGKILL after 3 s only for survivors;
  typed "yes" for root, system and other users; refuse PID 1, kernel threads, ourselves.
- Light theme: no mockup; checked from renders.
- No Mac/Windows machine: CI adds a step running procstream piped (one real sample) there.

## Later: after v0.3.0 (parked 2026-12-20)

Feature freeze until v0.3.0 ships and has had about a week of daily use. Parked ideas:
- Windows setup.exe (NSIS) and desktop launchers, as in nexusql: a terminal tool is run from a terminal, so only if users ask.
- Save and replay a recording: `S` saves the rewind buffer to a file, `procstream replay FILE`
  opens it. Candidate v0.4 headline. Recordings hold real command lines (once a token): warn
  on save, never upload.
- Config file: remember theme, sort, interval and the other flags.
- GPU: users will ask (btop has it); no CGO-free source on every OS, hard to test here (Intel HD).
  Way in: Linux sysfs first (AMD gpu_busy_percent, VRAM, temp; Intel gt_cur_freq_mhz only, busy
  % needs root perf counters), then NVIDIA via nvidia-smi when someone can test it; macOS
  unavailable; Windows perf counters maybe. Hidden entirely where nothing is readable.
- Skipped: per-process network traffic (Linux needs root and eBPF; would be blank for most).


1. Step 1 done and CI green on linux/macos/windows (draft PR #2). Step 2 in progress: redesign R1-R4 done (main screen matches the Main board); R5 done; 6 rewind done; 7 kill, signal, renice, filter syntax, follow, copy, open files and ports, help, command palette done; item 7 complete; 8: temperatures, battery, per-process disk I/O, services and containers done; item 8 complete; 9 motion, 10 flags and doctor done; 11 verification: goldens done (make golden), colour depths checked; --demo added (internal/demo) and VHS shots taken (make shots): they found and fixed NO_COLOR being overridden and --theme light unreadable on a dark terminal; CI doctor step added (cde804b, unpushed); footprint retest (full TUI, 160x48, 330 procs, i5-4210U, 70 s profile incl. startup): was 5.9% of a core with motion, 3-4% without; after disk counters from /proc/diskstats, the diagnosis memoized per sample, motion frames redrawing only tiles and core bars, row-cached canvas text and 20 fps: 3.2% with motion, 2.4% without; then reused scan buffers and GC at 200%: 2.6% with motion, 1.9% without; then motion eases only real events (no core-bar easing, CPU 10 points, rates x2 and 64 KiB/s) and no frame when nothing moves: 2.35% with motion, 1.88% without, side by side steady state, RSS ~30 MiB. Accepted for v0.3 (btop/htop/bottom never animate); Ptyxis check passed; item 11 done; next Step 3 release; the first push in a while showed macOS/Windows test failures (Unix-shaped fixtures, timer precision, locale), fixed; CI green on all three at 4556343. README still describes the v0.2 web dashboard: rewrite with the release. `make run` builds bin/procstream and runs it. The busiest-core experiment is in `git stash` (superseded).

## Constraints to remember

- [x] Windows updater (Step 3, done): renaming over a running .exe fails on Windows; rename the
  old binary aside first, then move the new one in.

- v0.3 release assets must keep `procstream_<ver>_linux_<arch>.tar.gz` + `checksums.txt`,
  or v0.2.1's `procstream update` can't find them.
- Distribution must cost $0 (unsigned); reuse nexusql's packaging.
- GitHub Actions in ci.yaml/release.yaml target Node 20 (deprecated); bump action versions with v0.3.
