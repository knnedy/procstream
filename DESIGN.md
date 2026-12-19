# ProcStream TUI design

The "flight deck": every metric on one shared clock, so rewind is part of the main screen.
Reference screenshots: https://claude.ai/artifact/LFVWZ8AYftFUdqmf4qfeXg

## Principles

1. **Time is the spine.** All lanes share one horizontal time axis; the newest sample is at the right edge.
2. **Calm by default.** No boxes on the main screen. Hierarchy comes from spacing, weight and one colour per meaning.
3. **Frames float.** Borders are only for overlays: details, confirmations, help, command palette.
4. **Never lie.** A metric the OS can't give is shown as unavailable, never as 0. In rewind, every number is from the cursor's moment.
5. **Light means light.** ProcStream shows its own CPU and memory, and draws nothing that isn't visible.

## Colour

One meaning per colour. Charts only turn warm at their highest values.

| Token | Dark | Light | 16-colour | Meaning |
| --- | --- | --- | --- | --- |
| `fg` | #e8eaf0 | #0f1117 | default fg | primary text |
| `sub` | #9aa1b2 | #4b5263 | default fg | secondary values |
| `muted` | #6b7280 | #6b7280 | bright black | labels, hints |
| `faint` | #3a4054 | #c9cdd8 | bright black | rules, idle cells |
| `track` | #1c2030 | #e6e8ef | (none) | meter tracks, badges |
| `sel` | #1a2333 | #e3ecf7 | reverse | selected row background |
| `accent` | #06b6d4 | #0891b2 | cyan | CPU, focus, key hints |
| `mem` | #a78bfa | #7c3aed | magenta | memory |
| `memCache` | #3b3266 | #ddd6fe | (omitted) | cache band above memory |
| `rx` | #2dd4bf | #0d9488 | green | download, disk read |
| `tx` | #818cf8 | #4f46e5 | blue | upload, disk write |
| `time` | #f59e0b | #b45309 | yellow | rewind, cursor, timestamps; root-owned processes |
| `danger` | #f87171 | #dc2626 | red | destructive actions only |
| `ok` | #10b981 | #059669 | green | live dot, process started |

- CPU chart gradient, bottom to top: #0891b2 → #06b6d4 → #7c83f6 → #c084fc → #f472b6.
- Heat strip ramp, idle to busy: #10141d → #0b3a4a → #0891b2 → #22d3ee → #a78bfa → #f472b6.
- Dimmed (after the rewind cursor, behind overlays): each colour blended 62% toward the background.
- Theme follows the terminal background (detected); `--theme dark|light` overrides.
- ProcStream never paints the terminal background.
- 256-colour terminals use the nearest colour. 16-colour terminals use the explicit column above, so meaning survives.
- `NO_COLOR` or `--color none`: no colour. Hierarchy comes from bold, dim and glyphs; nothing depends on colour alone.

## Glyphs

No Nerd Font required. All glyphs are standard Unicode that ships with every common monospace font.

- **Area charts:** eighth blocks `▁▂▃▄▅▆▇█`, one sample per cell.
- **Downward fills** (upload, write): reverse video over eighth blocks, so they work on any background.
- **Heat strip:** `▀` with fg = core i, bg = core i+1, giving two cores per row.
  Cores under 25% stay blank (idle jitter would draw as speckle), and colour comes in five steps, so work reads as blocks.
- **Stacked memory:** the boundary cell uses fg = used, bg = cache.
- **Meters:** eighth blocks on a `track` background. Never `▁` or `_` as a track.
- **Sparklines:** `▁`–`█`; idle values (under 2%) render blank, not as a flat line.
- **Markers:** `▲` started, `▼` exited, `◆` cursor on the events row, `│` cursor through lanes.
- **Rules:** `┄` between lanes, `─` header rule, `━` rewind rule.
- **Frames:** rounded `╭╮╰╯`, title set into the top border.
- **Selection:** `▌` in `accent`, plus `sel` across the whole row, styled as one segment.
- **Non-UTF-8 locale:** ASCII fallback (`#` blocks, `|` cursor, `+-` frames).

## Layout

### Size classes

| Class | Size | Lanes | Table |
| --- | --- | --- | --- |
| too small | under 80x24 | none | "ProcStream needs 80x24; this is WxH" |
| compact | 80–119 cols or under 40 rows | CPU 4, MEM 2, NET 1+1 | PID, NAME, MEM, CPU%, history 10 |
| wide | 120+ cols and 40+ rows | CPU 6, cores 4, MEM 3, NET 2+2, DISK 1+1 | + USER, THR, COMMAND, history 20 |

### Screen anatomy, top to bottom

1. **Header:** brand, host, inline meters (wide only), uptime, load, clock.
2. **Mode rule:**
   - Live: `● live ───`.
   - Rewind: amber `◂ REWIND 14:32:10 1m12s ago ━━━`.
3. **Lanes:** gutter on the left (label, value at the current moment, sub-value), chart on the right. In wide, lanes are separated by `┄`.
4. **Events row:** markers on the same axis.
5. **Axis:** `−5m … now` with minute ticks. In rewind, the cursor timestamp replaces nearby ticks.
6. **Event labels:** wide only, e.g. `▲ go build started`.
7. **Table title:**
   - Live: `Processes · 339 · grouped by app`.
   - Rewind: `Processes at 14:32:10 · 341 then, 339 now`.
8. **Process table:** fills the remaining height.
9. **Footer:** context key hints on the left; on the right, ProcStream's own `0.4% · 19M` (wide) or the mode (rewind).

### Process table

- **Grouping:**
  - Grouped by name by default: `▸ chrome  12`, with summed CPU, memory and threads.
  - `a` toggles grouping (by app), `t` toggles the tree, `enter` expands a group.
- **Sorting:** default sort is CPU descending. The sort column title is `accent` with `▾`/`▴`. `s` cycles the column; `S` reverses the order.
- **CPU% colour:**
  - Under 1: `muted`.
  - 1–10: `fg`.
  - Above 10: warms along the CPU gradient.
- **User column:** root and other users' names in `time` (amber), as a reminder that kill needs confirmation.
- **History column:** that process's CPU over the visible window.
- **Selection:** stays on the same process across refreshes (tracked by pid + start time), never by row index.

## Rewind

- **Enter:** `[` enters rewind one sample back; `]` steps forward, and stepping past `now` returns to live.
- **Navigation:**
  - `shift+[` / `shift+]` move one minute.
  - `{` / `}` jump to the previous and next event.
  - `esc` returns to live.
  - Mouse: click a lane to place the cursor; drag to scrub.
- **What changes:**
  - Everything right of the cursor dims.
  - Gutter values, table, details and title switch to the cursor moment.
  - The header meters stay live (labelled), so "now" is never lost.
- **Sampling:** continues while rewinding; the axis keeps moving and the cursor holds its timestamp.

## Overlays

- **Common rules:**
  - Framed, centred or docked right in wide.
  - The screen behind is dimmed.
  - `esc` always closes.
- **Details (`enter`):**
  - Name, count, owner, command, CPU chart for the window, memory, threads, top children.
  - In rewind: "at 14:32:10" against "now".
- **Kill (`x`):**
  - States the target, count, memory and owner.
  - States the signal plan: SIGTERM, then SIGKILL after 3 s.
  - `y` confirms (red), `n`/`esc` cancels, `t` kills only the selected process instead of the group.
  - Root, system or other users' processes add a second line in red and require typing `yes`.
- **Signal / renice:** `K` and `n`, same frame, with a list of choices.
- **Filter (`/`):** an inline input in the table title. It matches name, command and user as you type; `esc` clears it.
- **Command palette (`:`):** fuzzy list of every action with its key, so no one has to memorise shortcuts.
- **Help (`?`):** every key, grouped by screen.

## Motion

Terminals redraw whole cells, so motion is minimal and has to mean something.

- Lanes advance one cell per sample. No tweening of charts.
- Meters and big values ease to their new value over 150 ms (ease-out), at most 30 fps, only while visible.
- Overlays appear instantly; dimming the screen behind them is the transition.
- When nothing changed, nothing redraws. When the terminal is not focused, sampling slows (if the terminal reports focus).
- `--no-motion` turns easing off.

## Keys

Vim and arrows both work; mouse everywhere.

| Key | Action |
| --- | --- |
| `j` `k` / `↓` `↑` | move selection |
| `g` `G` / `home` `end` | top / bottom of table |
| `/` | filter |
| `s` `S` | sort column / reverse |
| `a` | group by app on/off |
| `t` | tree |
| `enter` | details / expand |
| `x` | kill (confirmation) |
| `K` | send signal |
| `n` | renice |
| `[` `]` `{` `}` | rewind step / event jump |
| `esc` | close overlay, clear filter, leave rewind |
| `:` | command palette |
| `?` | help |
| `q` / `ctrl+c` | quit |

Change from the mockups: they used `k` for kill and `g` for grouping, which clash with vim's up and top.
Kill is `x` and grouping is `a`; the real screens use these.

## States

- **Unavailable metric:** the lane shows `n/a` in `muted`, plus a one-line reason in details,
  e.g. "temperatures need root on this OS".
- **Starting:** lanes fill from the right as samples arrive. No spinner.
- **Permission denied on kill:** a frame with the OS error in plain words and what would work instead.
- **Process gone:** if the selected process exits, the row turns `muted` with `exited` for 2 s, then the selection moves to the next row.

## Writing

- Lowercase labels in lanes and gutters (`cpu`, `mem`); sentence case in overlays.
- Numbers: binary units (KiB, MiB, GiB), with one decimal under 10.
- Plain verbs: "kill 12", "cancel", "back to live". Never "Are you sure?".

## Verification for every screen

- **VHS screenshots** at 80x24 and 160x48 for dark truecolor, light truecolor, 256 colours, 16 colours and `NO_COLOR`.
- **Side-by-side check** against btop at the same size before a screen is called done.
- **`teatest` golden files** for layout at each size class, so changes in layout show up in review.
