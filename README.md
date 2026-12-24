# ProcStream

[![ci](https://github.com/knnedy/procstream/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/knnedy/procstream/actions/workflows/ci.yaml)
[![release](https://img.shields.io/github/v/release/knnedy/procstream)](https://github.com/knnedy/procstream/releases/latest)
[![license](https://img.shields.io/github/license/knnedy/procstream)](LICENSE)

A terminal system monitor that can **rewind**. It keeps the last 30 minutes in memory, so when
your laptop was slow a minute ago you can go back and see what did it.

One pure Go binary for Linux, macOS and Windows. Nothing to install alongside it, and nothing
leaves your machine.

![ProcStream in a terminal](docs/img/procstream.png)

## Rewind

Press `N` to jump back to the last spike, `[` and `]` to step a sample at a time, `c` to compare that
moment with now, `esc` to go back to live.

![Rewinding to a spike and comparing it with now](docs/img/rewind.gif)

## What slowed it down

Press `i` for a list of everything that slowed the machine in the history kept, with the app mainly
behind it. `enter` rewinds to that moment.

![The slowdown list](docs/img/slowdowns.png)

## What it shows

- **CPU, memory, network and disk** as big numbers with history, plus a bar per core and the
  CPU temperature.
- **A what's-wrong line** that names the cause: "cargo (7 processes) is using 3.8 of 4 cores",
  "firefox grew +900 MiB in 10 min", "the disk is busy writing 70 MiB/s · mostly rsync".
- **Processes grouped by app**, or as a tree, with per-process disk I/O, the systemd service or
  container a process runs in (Linux), and a leak watch for memory that only grows.
- **What a process has open:** files, ports and connections (`o`), and who holds a port
  (`:port 3000`).
- **Battery** with time left, and a warning when it is low.

Anything a system will not tell ProcStream is shown as unavailable, with the reason. It never
shows a made-up zero.

## Install

Linux and macOS:

```bash
curl -fsSL https://raw.githubusercontent.com/knnedy/procstream/main/install.sh | sh
```

Windows: download `procstream_<version>_windows_amd64.zip` from the
[latest release](https://github.com/knnedy/procstream/releases/latest), unzip it and run
`procstream.exe` in Windows Terminal.

The builds are not code-signed. The install script avoids macOS's quarantine prompt; on Windows,
SmartScreen may ask once.

## Try it

```bash
procstream --demo     # a made-up laptop with 12 minutes of history: try rewind and every key
procstream            # this machine
```

`--demo` never touches your real processes: kill, signal and renice only pretend.

## Keys

Press `?` for every key and `:` for the command palette. The ones to start with:

| Key | Does |
| --- | --- |
| `j` `k` or arrows, mouse | move; click a row, scroll the list |
| `/` | filter: `firefox`, `cpu>10`, `mem>1G`, `user:root`, `!name:kworker` |
| `s` / `a` / `t` | change the sort, group by app, show the tree |
| `enter` | open a group, or details |
| `[` `]` `{` `}` | step back and on a sample or a minute; `N` `n` previous and next spike |
| `p` | freeze now, to look closely |
| `x` / `K` / `r` | kill, send a signal, change priority (asks first; root's needs a typed `yes`) |
| `i` | what slowed this machine, when, and which app did it |
| `o` | open files, ports and connections |
| `y` | copy the PID or command |
| `f` | follow a process, pinned on top |
| `q` | quit |

It works in 80x24 and up, with or without colour (truecolor, 256, 16, or `NO_COLOR`), and needs
no special font.

## Options

```
--interval 1s        how often to sample (250ms to 10s)
--history 30m        how far back rewind reaches (1m to 2h)
--theme auto         auto, dark or light
--color auto         auto, truecolor, 256, 16 or none
--filter TEXT        start filtered, e.g. "cpu>10 !user:root"
--sort cpu           cpu, mem, pid, name, user, threads, disk or growth
--tree               start in the process tree
--pid 1234,5678      show only these processes
--no-mouse           leave the mouse to the terminal
--no-motion          numbers jump instead of easing
--save               keep the options given with it for next time
--reset              forget every remembered setting
--demo               the made-up laptop
```

ProcStream remembers the sort, grouping, tree and chart you choose with keys. Other options last for
one run unless you add `--save`: `procstream --theme light --save`. Filters are never remembered.

Piped (`procstream | less`), it prints one sample as text.

## When something looks wrong

```bash
procstream doctor
```

It says what works on this machine and why anything does not, plus ProcStream's own cost. Paste
it into a bug report. It changes nothing.

## Light on your machine

ProcStream reads only what the screen needs. On a 2014 laptop CPU with 330 processes it uses
about 2% of one core and 30 MiB of memory, with 30 minutes of history.

## Update

```bash
procstream update      # asks first; -y skips the question
```

It checks the download against the release's `checksums.txt` before replacing the binary. If
you installed to `/usr/local/bin`, run it with `sudo`. Coming from v0.2: the web dashboard is
gone; ProcStream is a terminal app from v0.3 on.

## Uninstall

```bash
sudo rm /usr/local/bin/procstream
```

## Build from source

Go 1.27 or newer. No cgo, ever.

```bash
git clone https://github.com/knnedy/procstream.git
cd procstream
make build     # bin/procstream
make check     # format, vet, tests, and macOS and Windows builds
```

## Contributing

Bug reports and fixes are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT © 2026 [knnedy](https://github.com/knnedy). See [LICENSE](LICENSE).
