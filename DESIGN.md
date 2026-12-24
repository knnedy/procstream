# ProcStream TUI design

Titled panels with big readable numbers, one large chart you switch between, the process
table with a details panel, and the last 30 minutes always one key away.
Approved mockups: https://claude.ai/artifact/MhwiCkVoihyQcs12NU49Vi

## Principles

1. **Everything is labelled.** Every panel has a title, every number a unit, every chart an axis or a scale.
   Nobody should have to guess what a mark means.
2. **Numbers first, charts second.** A quiet machine still reads well, because the big numbers carry
   the screen. Charts add the shape of the last minutes.
3. **Explain, don't just show.** When something is wrong, one plain sentence says what and who.
   When nothing is wrong, the screen says so and stays calm.
4. **Never lie.** A metric the OS can't give is shown as unavailable, never as 0. In rewind, every
   number is from the cursor's moment.
5. **Light means light.** ProcStream shows its own CPU and memory, and reads only what is on screen.

## Colour

Each metric owns one hue. Its second direction (upload, disk write) is a deeper tint of the same
hue. Amber means only rewind and timestamps of the past.

| Token | Dark | Light | 16-colour | Meaning |
| --- | --- | --- | --- | --- |
| `fg` | #e6e9ef | #10131a | default fg | primary text, big numbers |
| `sub` | #a3abbd | #3d4555 | default fg | secondary values |
| `muted` | #69728a | #5d6678 | bright black | labels, hints, units |
| `faint` | #2c3445 | #c9cfda | bright black | gridlines, tree branches, idle cells |
| `border` | #232a38 | #d3d9e3 | bright black | panel borders |
| `track` | #222a3a | #e6e9f0 | (none) | keycaps, meter tracks |
| `sel` | #1b2436 | #dfe8f5 | reverse | selected row background |
| `accent` | #5eead4 | #0f8f7e | cyan | CPU, focus, brand, selection bar |
| `mem` | #a78bfa | #6d4fd8 | magenta | memory used |
| `memCache` | #4c3f8f | #d9d0fb | (omitted) | memory cache |
| `net` | #7dd3fc | #0284c7 | blue | download |
| `netOut` | #0ea5e9 | #075985 | bright blue | upload |
| `disk` | #d9f99d | #65a30d | green | disk read |
| `diskOut` | #84cc16 | #3f6212 | bright green | disk write |
| `time` | #fbbf24 | #b45309 | yellow | rewind, past timestamps, root-owned processes |
| `danger` | #f43f5e | #e11d48 | red | destructive actions only |
| `ok` | #34d399 | #059669 | bright cyan | live dot, process started |

- **CPU gradient**, idle to full, dark: #5eead4 → #66e4e0 → #72dbef → #7dd3fc → #fcd34d → #fb7185.
  The CPU chart uses its colours from #72dbef up, by height, blended in OKLab with even steps
  (under 0.03 a half row). Full cells are `▀`, two colours a row.
  16 colours and ASCII fall back to a colour per row.
  Light: #0f8f7e → #0e8794 → #0b7aa8 → #0369a1 → #b45309 → #e11d48.
  Load stays cool (mint to sky) up to 60%, turns yellow near 80% and coral at 100%.
- **No fills:** everything sits on the terminal's own background, so there is never a colour seam
  between the terminal and ProcStream. Panels are borders; focus is a border in the metric's colour.
  The only tints (keycaps, selected row) are derived from the background the terminal reports.
- **Dimmed** (after the rewind cursor, behind overlays): each colour blended 62% toward the background.
- **Theme** follows the terminal background (detected); `--theme dark|light` overrides, and then
  brings its own background and text colour (`bg` token) for the session, so light on a dark
  terminal stays readable; the terminal's colours return on exit.
- **256-colour** terminals use the nearest colour. **16-colour** terminals use the explicit column above,
  so meaning survives.
- **`NO_COLOR` or `--color none`:** no colour. Hierarchy comes from bold, dim and glyphs; nothing depends
  on colour alone. `NO_COLOR` counts when set and not empty (no-color.org), and holds even when the
  terminal later reports truecolour; `--color` beats it.

## Glyphs

No Nerd Font required. All glyphs are standard Unicode that ships with every common monospace font.

- **Panels:** rounded `╭╮╰╯` with `─` `│`; the title is set into the top border, extra facts at its right end.
- **Big numbers:** a 3×5 pixel font drawn with `▀ ▄ █`, three rows tall. Units sit small on the bottom row.
- **Charts and sparklines:** eighth blocks `▁▂▃▄▅▆▇█`, one sample per cell; under 2% draws nothing.
- **Core bars:** vertical eighth-block bars, three cells wide, with the value and `c0` label below.
- **Meters:** full blocks for used, cache in its own colour, `─` in `faint` for free.
- **Tree:** `├ └` in `faint`. **Groups:** `▸` closed, `▾` open, with the count in `muted`.
- **Markers:** `▲` started, `▼` exited, `●` live, `◀` rewind, `◆` brand.
- **Selection:** `▌` in `accent` (amber in rewind) plus `sel` across the row.
- **Keycaps:** the key in bold `fg` on `track`, padded by one space each side, label in `muted`.
- **Non-UTF-8 locale:** ASCII fallback (`#` blocks, `+-|` frames, `>` and `v` for groups).
- Terminals that draw box and block glyphs themselves (VTE, kitty, WezTerm, Ghostty, Alacritty,
  Windows Terminal, iTerm2) join them seamlessly; font-drawn terminals may show hairline gaps.

## Layout

### Size classes

| Class | Size | Shows |
| --- | --- | --- |
| too small | under 80x24 | "ProcStream needs 80x24; this is WxH" |
| compact | 80–119 cols or under 30 rows | header, 4 small tiles, process panel, history bar, keys |
| wide | 120+ cols and 30+ rows (big chart shrinks to fit) | header, 4 tiles, big chart with core bars, process and details panels, history bar, keys |

### Wide, top to bottom

1. **Header (1 row):** `◆ procstream`, user@host, OS, cores, uptime. Right: `● LIVE` and the clock,
   or the amber rewind badge `◀ 14:03:12 · 24 min ago` with `esc live`.
   - Battery, left of `● LIVE`, only on machines with one and only when it fits: wide
     `battery 62% · 2h10m left · 9.8 W`, `battery 40% charging · 45 min to full` (`ok`),
     `battery 80% · plugged in`, `battery full`; compact `bat 62%` (`+` when charging). The percent
     turns amber at 20% and danger at 10% while draining. Read every 10 s (Linux sysfs, energy or
     charge; macOS pmset; Windows GetSystemPowerStatus). Mice and headsets are not counted.
2. **What's wrong line (1 row, only when something is):** amber tag (`▲ CPU`, `▲ MEM`, `▲ DISK`,
   `▲ SWAP`) and one sentence naming the cause, e.g. "cargo (7 processes) is using 3.7 of 4 cores".
   `w` (or a click on the line) selects the culprit. When all is well the row reads "all quiet" in
   `muted`, with the busiest app and, when live, how many slowdowns the history holds ("2 slowdowns
   in the last 30 min", the count amber; recounted every 30 s and when trouble ends). A family is a process and its descendants, stopping below shells,
   terminals and desktops, and never crossing users. Thresholds (10 s average, on/off so it never
   flickers): CPU 75/60%, memory 90/85% (95% outranks CPU), swap 50/40%, disk 50/30 MiB/s,
   CPU temperature 90/85 °C. The disk line names who when one app is at least 30% of the I/O
   we can see: "the disk is busy writing 70 MiB/s · mostly rsync at 62 MiB/s"; `w` selects it.
   Thresholds continue: CPU temperature 90/85 °C, battery 10/12% while draining (`▲ BAT` "the battery is at 8%; about
   14 min left · plug in soon"). Heat joins the CPU sentence when the CPU is busy (`… 3.6 of 4 cores ·
   92°C`); hot while idle gets its own `▲ HOT` line: "the CPU is at 94°C while mostly idle; check
   the fan and vents".
3. **Tiles (8 rows):** four equal panels titled `1 CPU`, `2 MEMORY`, `3 NETWORK`, `4 DISK`.
   - Big number (CPU %, memory used, download rate, disk read rate) in the metric's colour, unit beside it.
   - Two facts at the right: CPU top core and frequency; memory total and swap; upload and interface;
     disk write and device. CPU adds a third, `temp 74°C`, on the CPU heat ramp (50 °C cool, 95 °C
     the top), absent when unavailable. Compact shows the temperature after `top 99%` when it fits.
   - Temperature: the CPU package sensor (Linux hwmon: coretemp, k10temp, zenpower, cpu_thermal,
     else acpitz; macOS IOKit; Windows WMI, which needs admin, else "temperatures need admin on
     Windows"). Read at most every 5 s; it rewinds with the rest.
   - A sparkline (memory: a used/cache/free meter) and one caption (load, legend, scale).
   - The tile whose chart is open has a border and title in its own colour.
4. **Big chart (11 rows):** titled with the metric and window (`CPU · last 2½ min`).
   - Y labels 100%, 50%, 0% with dotted gridlines; time labels along the bottom; `now` at the right.
   - Network and disk show in (up) and out (down) on one shared scale, the scale printed.
   - CPU adds core bars at the right, one per core (or per range of cores showing the busiest),
     labelled with value and `c0`.
   - Keys `1`–`4` (or a click on a tile) switch the chart.
5. **Process panel (left, about two thirds) and details panel (right):** fill the remaining height.
6. **History bar (1 row):** the whole 30 minutes of CPU as a sparkline, ending `● LIVE`.
   In rewind it turns amber with the cursor marked and `24m ago` at the right.
7. **Keys (1 row):** keycaps for the context's main actions.

### Compact

Header; the what's wrong line; four tiles of 20 columns showing value, one fact and a sparkline; the process panel
(PID, NAME, USER, MEM, CPU%, last 2 min); history bar; keys. No big chart; `enter` opens details as an overlay.

### Process panel

- **Title:** `Processes · 312 · grouped by app`, `/ filter` at the right of the border.
  In rewind: `Processes at 14:03:12 · 298`.
- **Columns (wide):** PID, NAME, USER, THR, MEM, CPU%, DISK/s, LAST 2 MIN, COMMAND. The first layout
  that fits wins, COMMAND needing 12 columns: all; LAST 2 MIN at 12; without THR; without DISK;
  then without COMMAND (DISK, then THR, kept if they fit); compact is PID, NAME, USER, MEM, CPU%,
  history. DISK/s appears only once some process's I/O can be read.
- **DISK/s:** read plus write per second in `disk`; under 1 KiB `0` in `faint`; unreadable `-` in
  `faint`, the reason in details (`disk  n/a: needs root (another user's)`), never a fake 0.
  Details show `disk  read 614 KiB/s · write 19 MiB/s`, `idle`, and `(3 of 5 readable)` for a part.
  Linux /proc/PID/io (storage bytes; own processes, all as root, never attempted otherwise);
  writes later cancelled (a temp file deleted before it reached disk) are taken off, the counter
  never running backwards; network filesystems (NFS, SMB) are not counted. Windows counts all
  I/O, network included, so there the column is `I/O/s`, details say `i/o`, and the disk line
  never names a culprit from it. macOS cannot read it without CGO and says so.
- **Always sampled (decided 2026-12-20):** ~3 ms per 2 s scan, even when no view shows it, so
  rewind can answer who hammered the disk earlier and the disk line can name who now.
- **Grouping:** by app by default (`▸ firefox 9` with summed CPU, memory and threads). `a` toggles,
  `t` tree, `enter` opens a group.
- **Sorting:** CPU descending by default; the sort column title is `accent` with `▾`/`▴`. `s` cycles
  through the columns on screen (and leak watch), `S` reverses.
- **CPU%:** under 1 in `muted`; above, coloured along the CPU gradient; 50 and over in bold.
- **User:** root and other users in `time`, as a reminder that kill asks first.
- **LAST 2 MIN:** that process's CPU on a square-root scale, in one colour per row (its current load's).
- **Selection:** follows the process (pid + start time), never the row index.
- **Service and container (Linux):** read once per process from its cgroup. Details show
  `service  NetworkManager (system)` or `(user)`, and `container  docker 3f2a9c1b12ab` (podman,
  kubernetes, lxc, machine too), for a group only when every member shares it. Filter terms
  `service:` / `svc:` and `container:` / `ctr:` (`container:any` for any). Killing a service's
  process adds "Run by the NetworkManager service, which may restart it." and, in bold,
  `systemctl stop NetworkManager` (`--user` for user services) "keeps it down."
- **Follow (`f`):** pins the selected process or group (with its open children) above the sorted
  rows, kept selected so the details panel tracks it; a filter never hides it. The title says
  `following pipewire` (amber in rewind). When it exits, the row stays, muted:
  `pipewire exited 14:21:12` with `peak 1.4 GiB · 98%` in the command column, until unfollowed.
  `f` again, `esc`, or moving the selection away stops it ("stopped following"). In rewind it is
  pinned only where it exists at the cursor's moment.
- **Leak watch:** a process whose memory grew steadily over 10 minutes (watched 5+ min, +64 MiB or
  more, rising in every third of the span) shows `↗ +420 MiB/10m` in `time` at the start of COMMAND
  (after the name in compact); the `s` cycle includes growing (`↗MEM`).
- **Exited processes:** stay 2 s, muted, marked `exited`. In rewind, processes that have since died are
  marked `gone now` in `time`.

### Details panel

Border in `accent` (amber in rewind), titled `name · pid`.

- Name in bold with a short description, then the full command in `muted`.
- `CPU` and `MEM` with values, a fact each (`one full core`, `peak 640 MiB`) and a sparkline each.
- Facts: user, threads, started (time and age), parent, state; on Linux also service or container.
- Ports and open files on demand (`o`).
- **ACTIVITY:** the latest notable events (CPU ≥ 10% or memory ≥ 256 MiB), newest first, with time,
  marker and peak. In rewind, the cursor's moment is marked `● you are here`.
- Keycaps for kill, renice and tree at the bottom.

## Rewind

- **Enter and step:** `[` goes back one sample; `]` forward; past `now` returns to live.
  `{` `}` move one minute; `n` `N` jump to the next and previous spike; a click or drag on the chart
  or the history bar scrubs (a click on the live 2-minute chart enters rewind at that moment).
  A held drag follows its strip even off it; the newest column or past it returns to live.
  The cursor stops at the oldest sample; `esc` returns to live (after closing an overlay).
- **Freeze:** `p` enters rewind at the current moment, so rows stop moving while you read; the
  badge says `frozen` until time moves on. `p` again returns to live.
- **Spikes:** found on the focused chart's metric over the whole history: runs over the usual
  level (the median) by a quarter of the way to the top, at least 15 points for CPU and memory,
  at least double and real traffic for network and disk; a 3 s dip does not split one. The cursor
  lands where it got bad (90% of its top) plus 2 s, so a process sample has caught up and the list
  shows the cause. From live, `n` or `N` jumps to the latest. A note says when there is none.
- **Marks:** `m` then a letter names the moment shown; `'` then a letter jumps to it. Letters sit
  reversed in `time` on the history bar and on the chart's top border. Marks older than the
  history are dropped when used.
- **Notes:** short messages ("mark a at 14:03:12", "no earlier spike") replace the keys for 3 s.
- **Compare:** `c` opens a framed overlay, `Compare · 14:03:12 → now`, sized to its content: the
  system then, now and the change (warm `time` for more load, calm `ok` for less, `no change`),
  then by app: started (with what they use now), exited (with their peak), grew most and busier
  (apps present at both moments). Only notable processes count as started or exited. From live it
  compares with 5 minutes ago. It is modal: `esc` or `c` closes it.
- **Judging a past moment:** the what's wrong line averages 3 s instead of 10 s in rewind.
- **What changes:** the big chart zooms out to the whole history with an amber cursor and dims after it;
  tiles show the cursor's values with the time in their border (wide only: compact tiles have no room,
  the header badge says when); the table and details show that moment. Processes that have exited
  since are muted with `gone now`; details say `exited 14:21:12`, CPU reads `at 14:03:12`, and the
  activity feed marks `● you are here` among the events around the cursor. The what's wrong line
  judges the cursor's moment on its own (no hysteresis), so `w` selects what was wrong then.
- **Sampling** continues while rewinding; the cursor holds its timestamp.

## Overlays

- Framed, centred; the screen behind is dimmed; `esc` always closes.
- **Kill (`x`):** target, count, memory, owner, and the plan (SIGTERM, then SIGKILL after 3 s).
  `y` confirms (red), `n`/`esc` cancels. Root, system or other users' processes require typing `yes`.
  With tagged processes (`space`), it lists them all.
  - Target: the tagged processes, else the selected row (a group is every member). In rewind,
    only processes still running now. Frame and title in `danger`: `Kill · firefox · 9 processes`.
  - Body: count, memory and owners; the command for one process; the plan; then, in `muted`,
    what is skipped: PID 1, kernel threads and ProcStream itself are never touched from here.
    Risky targets add, in bold `danger`, `▲ Owned by root (2), postgres (1): type yes to kill.`
    and the kill keycap appears only once `yes` is typed. The key of the kill keycap is red.
  - The kill runs in the background; a note reports it: `chrome · 15 processes: 14 exited,
    1 killed`. Failures stay three times longer, in `danger`, with the reason.
  - Tagging moves the selection down, like a file manager. A tagged row shows `●` in `danger`
    where the selection bar goes (the bar itself turns red when selected); the panel title says
    `3 tagged`; the key bar becomes `x kill tagged · space tag · esc untag all`.
- **Signal / renice:** `K` and `r`, same frame, with a list of choices.
  - Same targets, skips and typed `yes` rule as kill (any action on root, system or another user's
    processes needs it). The list comes first, the facts below it; `j` `k` choose, `enter` applies.
  - Signal (frame in `danger`): TERM, INT, HUP, QUIT, KILL, STOP, CONT, USR1, USR2, each with what
    it does in plain words. Windows offers only KILL ("end the process now").
  - Renice (frame in `accent`): nice 19 (lowest) down to −20 (highest), starting on the current
    level, marked `● now`. Windows offers its classes idle to high (never realtime). Raising
    priority without root fails with "only root can raise priority".
  - A note reports the outcome: `sent HUP to firefox · 9 processes`, or `2 of 9 failed (…)`.
- **Filter (`/`):** inline in the panel title. Plain text matches name, command and user; `cpu>50`,
  `mem>1G`, `user:root`, `pid:123` narrow it.
  - Words separated by spaces must all match. `cpu` is % of one core (as the CPU% column shows),
    `mem` takes K M G T (base 1024; bare means MiB), `thr` counts threads; with `>` `<` `>=` `<=` `=`.
    `user:` is exact; `name:` and `cmd:` contain; `pid:1,2,3`; `state:` prefixes (running,
    sleeping, disk, stopped, zombie, idle). `!` negates any term. A process with no CPU value
    yet never passes a CPU test.
  - Filters match single processes; groups show the members that pass.
  - An empty filter shows `try cpu>50 mem>1G user:root !name:code` in `muted`. A term that does not
    parse is named in bold `danger`: `not understood: cpu>x` (not while it is still being typed).
- **Command palette (`:`):** fuzzy list of every action with its key; also `port 3000` and `kill name`.
- **Copy (`y`):** frame in `accent`, `Copy · cargo`, each choice with its key and the exact text:
  `p` PID (every PID of a group), `c` command, `s` summary (`cargo, 3.6 cores, 1.9 GiB at 14:27:32`,
  the cursor's moment in rewind). `j` `k` and `enter`, or the letter, copy. The text goes to the
  terminal (OSC 52, works over SSH) and, on a local session, to wl-copy, xclip, xsel, pbcopy or clip,
  since some terminals ignore OSC 52. The note is honest: `copied PID 41790`, or `… through the
  terminal; if it does not paste, install wl-clipboard` when no tool took it.
- **Open (`o`):** what the selected process or group has open, read once in the background
  (`reading…` meanwhile), never sampled. Frame in `accent`, `Open · firefox · 9 processes`, three
  sections: LISTENING (address in bold `net`), CONNECTIONS (`local → remote  established`), FILES
  (fd and path, with pipes and other handles counted in the header). A group adds a PID column and
  reads at most 32 processes, saying how many it skipped. When the OS hides it, the section says
  why (`hidden: another user's process (run ProcStream with sudo to see it)`), never an empty list.
  `j` `k`, `ctrl+d` `ctrl+u`, `g` `G` scroll. Linux reads /proc (the process's own network
  namespace); Windows uses the OS tables; macOS uses lsof with a 2 s limit, reported if missing.
- **Ports in details:** a `listens  3000, 8080` fact for the selected process, re-read every 5 s
  only while the details panel shows it (Linux and Windows; on macOS only `o` reads it, as lsof is
  too heavy to poll).
- **Command palette (`:`):** frame in `accent` a sixth of the way down, `: text` with a block
  cursor, then up to 10 matches: name in bold, what it does in `sub`, its key in `accent` on the
  right so the palette teaches the keys. Ranking: name prefix, then word prefix or initials (`sg` is
  sort growth), then letters in order. A command with a key replays that key, so both always agree.
  Commands with an argument preview it: `port 3000` (who listens, looked up once in the background,
  then the list filters to `pid:…`, one row each, with a note naming them, or "nothing listens on
  port 3000", or "held by another user's process; run ProcStream with sudo to see which"),
  `pid 1234,5678`, `go 14:20` / `go -5m` (rewind, "history starts at …" when too early),
  `filter …`, and `sort mem` and the other columns. Enter on one missing its argument waits for it.
  `tab` completes, `↑` `↓` or `ctrl+n` `ctrl+p` choose, `esc` or backspace on empty closes.
- **Key bar:** only keys the screen does not show elsewhere, most useful first, eight at most with
  `? help` and `q quit`. Wide: open group, sort, open files, rewind, slowdowns, all commands. Compact:
  details, kill, rewind, slowdowns, all commands. The last ones fall off when narrow; ProcStream's own
  usage shows only when every key fits. The process panel always shows `/ filter`.
- **Slowdowns (`i`):** everything that slowed this machine in the history kept, newest first.

  ```
  ╭─ Slowdowns · last 30 min ────────────────────────────────────── 5 found ─╮
  │                                                                          │
  │   STARTED   LASTED         WHAT  WORST       MAINLY                      │
  │ ▌ 14:26:14  1m18s  ● now   CPU   97%         cargo · 3.6 of 4 cores      │
  │   14:21:40  42s            DISK  118 MiB/s   rsync · 96 MiB/s            │
  │   14:15:02  3m10s          MEM   93%         firefox · grew 900 MiB      │
  │   14:09:31  25s            CPU   88%         spread over many processes  │
  │   14:02:55  1m05s          HOT   94°C        chrome · 2.1 of 4 cores     │
  │                                                                          │
  │ enter  rewind there    j k  choose    esc  close                         │
  ╰──────────────────────────────────────────────────────────────────────────╯
  ```

  - The rules are the what's wrong line's own, over its 10 s average, so both always agree: CPU
    from 75% until under 60%, memory from 90% (or swap from 50%), disk from 50 MiB/s, CPU from
    90 °C. A lull under 10 s does not split one. Shorter bursts stay with `n` `N`. No battery.
  - Heat during a CPU slowdown is not a second row. A gap (suspend) ends a run.
  - WORST is the highest 10 s average. MAINLY is the app that used most over the whole run, not at
    one instant, and only if that was 30% of the whole; else `spread over many processes`. Memory
    names who grew, or holds most, at the worst moment. Disk says `not visible by app`
    when the system hides most of it (always on Windows and macOS). It never guesses.
  - Still going: `● now` in `time`. Already going when the history starts: `earlier`, and `4m+`.
  - `enter` or a click rewinds to the end of its worst 10 s and selects the app.
    `j` `k` choose, `esc` or `i` closes.
  - Read once when opened, so rows never move while choosing; nothing is computed while closed.
  - Empty: `nothing slowed this machine in the last 12 min`, with the history really kept so far.
  - Frame in `accent`; the tag in its metric's hue, WORST in bold, the rest `sub`. Fits 80x24.
- **Help (`?`):** every key in groups (Move, View, Act, Rewind, Filter, Mouse, Anywhere), packed
  into up to three balanced columns (two at 80 wide, scrolling with `j` `k` when it does not fit),
  framed in `accent` and sized to its content. The group for the current mode is lit `accent` with
  `● now` (Rewind while rewinding, Act with tags, Filter with a filter). Modal: only scroll, `esc`,
  `?` and `q` work. `? help` is pinned beside `q quit` in the key bar, so it never falls off.

## Motion

- Charts advance one cell per sample. No tweening of charts.
- Big numbers and meters ease to their new value over 150 ms (ease-out), at 20 fps, only while visible:
  the four tile numbers and the memory meter (core bars jump: they swing every second). Ease-out
  cubic, from wherever the value is when a new target arrives. Only real events ease: CPU by 10
  points, memory by half a cell, a rate halving or doubling and moving 64 KiB/s; jitter jumps, so a
  busy-but-steady machine draws no extra frames (btop, htop and bottom never animate). Rewind
  jumps: scrubbing must be instant. The frame clock runs only while something moves; animation
  frames reuse the built rows and sparklines (≈1.3 ms against ≈2.5 ms for a full frame, 330 procs).
- Overlays appear instantly; dimming the screen behind them is the transition.
- Nothing redraws when nothing changed; sampling slows when the terminal loses focus.
- `--no-motion` turns easing off.

## Command line

- `procstream [options]`, `procstream doctor`, `procstream update [-y]`, `procstream version`,
  `procstream --help`. Piped or redirected, it prints one sample as text.
- Options: `--interval 1s` (250ms–10s; processes every second interval; charts keep one column per
  sample), `--history 30m` (1m–2h), `--theme auto|dark|light`, `--color auto|truecolor|256|16|none`,
  `--filter TEXT`, `--sort cpu|mem|pid|name|user|threads|disk|growth`, `--tree`, `--pid 1,2`,
  `--no-mouse`, `--no-motion`, `--demo`.
- `--demo` plays a made-up laptop (`internal/demo`): 12 minutes of history at once, then live; a
  cargo build runs from minute 10.7 to 16.7. The header shows a `DEMO` badge in reverse `accent`
  and `dev@laptop`. Kill, signal and renice only pretend (killed demo processes exit), open files
  and ports are made up: nothing reaches this machine. Needs a terminal.
- **Remembered settings:** one small file, `procstream/settings.json` in the user's config folder
  (`~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows).
  - Choices made with keys are kept on quit: the sort and its direction, grouping or tree, the chart.
  - Options are kept only when asked: `procstream --theme light --interval 2s --save` starts that way
    from then on. That covers every option but `--filter`, `--pid` and `--demo`, which refuse it.
  - An option typed now always beats a saved one, for that run only (`--no-mouse=false`
    turns one off). `--reset` forgets everything and exits.
  - Never saved: filters, `--pid`, process names, marks or history. `--demo` and piped output neither
    read nor write it.
  - A bad value is skipped with a note naming it; a damaged file is left as it is until `--reset`.
    ProcStream still starts. Under sudo with the user's own home, nothing is written.
- A bad value exits 2 with one line naming what works: `--interval 50ms: use 250ms to 10s`.
- `doctor` prints plain text for bug reports: version and machine, terminal, every system reading,
  per-process coverage (`disk I/O  156 of 327 readable; others: needs root (another user's)`),
  open files and ports, the clipboard tool, and ProcStream's own cost. `ok` / `n/a` with the reason;
  `-` for facts (colour when piped). It changes nothing and copies nothing.

## Keys

| Key | Action |
| --- | --- |
| `j` `k` / `↓` `↑` | move selection |
| `g` `G` / `home` `end` | top / bottom |
| `1` `2` `3` `4` | chart: CPU, memory, network, disk |
| `/` | filter |
| `s` `S` | sort column / reverse |
| `a` / `t` | group by app / tree |
| `enter` | open group; details overlay (compact) |
| `w` | select the culprit named by the what's wrong line |
| `space` | tag process |
| `x` / `K` / `r` | kill / signal / renice |
| `f` | follow the selected process |
| `y` | copy pid, command or summary |
| `o` | ports and open files |
| `[` `]` `{` `}` | rewind one sample / one minute |
| `n` `N` | next / previous spike (rewind) |
| `p` | freeze |
| `m` `'` | mark / jump to mark |
| `c` | compare cursor with now |
| `i` | slowdowns: what slowed this machine, and when |
| `esc` | close, clear filter, back to live |
| `:` | command palette |
| `?` | help |
| `q` / `ctrl+c` | quit |

## States

- **Unavailable metric:** `n/a` in `muted`, plus a one-line reason in details,
  e.g. "temperatures need admin on Windows".
- **Starting:** charts fill from the right as samples arrive. No spinner.
- **Permission denied:** a frame with the OS error in plain words and what would work instead.
- **All quiet:** the what's wrong line says so; nothing flashes.

## Writing

- Panel titles in capitals for tiles (`CPU`, `MEMORY`), sentence case elsewhere.
- Numbers: binary units (KiB, MiB, GiB), one decimal under 10.
- Plain verbs: "kill 12", "cancel", "back to live". Never "Are you sure?".
- Diagnosis names a process and a quantity: "firefox grew +900 MiB in 10 min", never "high memory".

## Verification for every screen

- **VHS screenshots** (`make shots`, tapes in `scripts/vhs`, from `--demo`) at 80x24 and 160x48 for
  dark truecolor, forced light, 256 colours, 16 colours and `NO_COLOR`, plus auto in a light terminal.
- **Real-terminal check** in Ptyxis before a screen is called done.
- **Golden files** (`make golden`, `internal/tui/testdata/golden`) for layout at each size class and
  every overlay, as plain text from the demo laptop; a colour-depth test checks the codes sent.
