# ProcStream

[![ci](https://github.com/knnedy/procstream/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/knnedy/procstream/actions/workflows/ci.yaml)
[![release](https://img.shields.io/github/v/release/knnedy/procstream)](https://github.com/knnedy/procstream/releases/latest)
[![license](https://img.shields.io/github/license/knnedy/procstream)](LICENSE)

> **This branch is being rebuilt as a terminal UI (v0.3).** The web dashboard described below is v0.2, which lives on `main`. See [DESIGN.md](DESIGN.md) for where it is going.

A lightweight, self-contained Linux system monitor that serves a real-time web dashboard over your local network. No installation required — just download and run a single binary.

![ProcStream Dashboard](https://raw.githubusercontent.com/knnedy/procstream/main/preview.png)

---

## Features

- **Single binary** — no Node.js, no Go, no dependencies. One file, run it anywhere.
- **Real-time metrics** — CPU, RAM, disk, and network I/O streamed over WebSocket at 500ms intervals.
- **Process manager** — sortable, searchable, virtualised process table with safe kill support.
- **Local by default**: binds to `127.0.0.1`. Pass `-host 0.0.0.0` to open it on your LAN, but anyone on that network can then see and kill your processes.
- **Per-core CPU** — individual core utilisation breakdown.
- **60s timeline** — rolling history chart for CPU and RAM.
- **Dark & light theme** — clean terminal-inspired UI, toggleable at runtime.
- **Permission-safe kills** — only processes owned by the running user can be terminated. Root processes are always protected.

---

## Installation

### Download the binary

```bash
curl -fsSL https://raw.githubusercontent.com/knnedy/procstream/main/install.sh | sh
```

Then run:

```bash
procstream
```

That's it. Open your browser at `http://localhost:7070`.

---

## Usage

```
Usage of procstream:
  -host string
        network interface to bind (default "127.0.0.1")
  -port int
        TCP port for the web server and WebSocket endpoint (default 7070)
  -interval duration
        metrics scrape and broadcast interval (default 500ms)
  -version
        print version and exit
```

### Examples

```bash
# run with defaults
procstream

# run on a custom port
procstream -port 9090

# restrict to localhost only
procstream -host 127.0.0.1

# increase scrape interval to reduce CPU overhead
procstream -interval 1s

# check version
procstream -version
```

---

## Dashboard

| Tab           | Contents                                                                                              |
| ------------- | ----------------------------------------------------------------------------------------------------- |
| **Overview**  | CPU, RAM, disk and network gauges · swap usage · 60s timeline chart · top 5 CPU and RAM processes     |
| **Processes** | Sortable, searchable virtualised process table · tree/flat view · CSV export · kill with confirmation |
| **System**    | Hostname, OS, kernel, CPU model and frequency · per-core breakdown · storage and swap · network I/O   |

---

## Process Management

ProcStream enforces native Linux user-space permission boundaries without requiring `sudo`.

- Every process in the table has a `canKill` flag determined server-side by comparing the process owner UID against the UID of the user running the binary.
- The **Kill** button is only enabled for processes you own.
- Root and system processes (`UID 0`) are always protected regardless of who runs the binary.
- Kill requests are verified server-side on every request — the frontend flag is UX only.

---

## Manual Installation

If you prefer to install manually:

```bash
# amd64
curl -L https://github.com/knnedy/procstream/releases/latest/download/procstream_linux_amd64.tar.gz | tar -xz
sudo mv procstream /usr/local/bin/

# arm64 (Raspberry Pi, ARM servers)
curl -L https://github.com/knnedy/procstream/releases/latest/download/procstream_linux_arm64.tar.gz | tar -xz
sudo mv procstream /usr/local/bin/
```

---

## Building from Source

**Requirements**

- Go 1.22+
- Node.js 18+
- pnpm

```bash
git clone https://github.com/knnedy/procstream.git
cd procstream
make build
./bin/procstream
```

---

## Verifying Downloads

```bash
curl -L https://github.com/knnedy/procstream/releases/download/v0.1.0/checksums.txt -o checksums.txt
sha256sum -c checksums.txt
```

---

## Updating

```bash
procstream update      # asks before installing; -y skips the question
```

It downloads the latest release and checks it against `checksums.txt` before replacing the binary. If you installed to `/usr/local/bin`, run it with `sudo`.

## Uninstalling

```bash
sudo rm /usr/local/bin/procstream
```

---

## Tech Stack

| Layer        | Technology                                                   |
| ------------ | ------------------------------------------------------------ |
| Backend      | Go, `net/http`, `coder/websocket`, `gopsutil/v4`, `lipgloss` |
| Frontend     | Next.js 16, TypeScript, Tailwind CSS, shadcn/ui, Recharts    |
| Distribution | Single binary via `go:embed`                                 |

---

## License

MIT © 2026 [knnedy](https://github.com/knnedy) — see [LICENSE](LICENSE) for details.
