# ProcStream

Cross-platform system monitor (Linux, macOS, Windows). One Go engine, two front ends:

- `procstream`: pure Go (CGO_ENABLED=0) binary with a Bubble Tea v2 TUI and `serve` mode.
- ProcStream desktop app: Wails v3 + static React/Tailwind/shadcn (Base UI) frontend.
  Metrics via gopsutil v4 behind a Collector interface.

## Commands (adjust)

- `go build ./... && go test ./...`
- TUI: `go run ./cmd/procstream`
- Desktop: `wails3 dev` in the desktop module

## Rules

- Strict bottom-up order: collector -> engine -> transports -> TUI/desktop. Ask before big structural changes.
- The TUI binary must never import Wails or need CGO.
- Every metric works per OS or is reported as unavailable; never fake a zero.
- ProcStream must stay light: measure its own CPU/RAM; no work when a view is hidden.
- Default bind 127.0.0.1; remote access needs a token. Never kill root/system processes without confirmation.
- Comments max 2 lines. Conventional commits, one per feature.

## UI

- One shared theme (tokens) for TUI and desktop; the existing theme is the starting point.
- impeccable: design direction, critique, audit, polish (desktop). emil-design-eng: motion and interaction (desktop).
- TUI: keyboard-first, vim keys, mouse support, works in 80x24, degrades without true color.

## Git

- Commit messages must not include Co-Authored-By, "Generated with Claude Code", Claude-Session, or any AI attribution trailer.
