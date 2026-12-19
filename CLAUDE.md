# ProcStream

Cross-platform terminal system monitor (Linux, macOS, Windows). One pure Go binary
(CGO_ENABLED=0) with a Bubble Tea v2 TUI. Metrics behind a Collector interface
(gopsutil v4, direct OS reads where hot). Signature feature: in-memory rewind of recent history.

## Commands (adjust)

- `go build ./... && go test ./...`
- TUI: `go run ./cmd/procstream`

## Scope (v1)

- TUI only. No web dashboard, desktop app, daemon, serve/API or alerts; ask before adding any.
- Distribution costs $0 (unsigned), reusing the nexusql packaging pattern.

## Rules

- Strict bottom-up order: collector -> engine (sampling, ring buffer) -> TUI. Ask before big structural changes.
- No CGO, ever.
- Every metric works per OS or is reported as unavailable; never fake a zero.
- ProcStream must stay light: measure its own CPU/RAM; sample only what the visible view needs.
- Never kill root/system processes without confirmation.
- Comments max 2 lines. Conventional commits, one per feature.

## UI

- The look is the product: it must beat btop/bottom side by side. Design before code.
- One theme token file; the existing dark theme (web/src/app/globals.css) is the starting point.
- Keyboard-first, vim keys, mouse, works in 80x24, degrades truecolor -> 256 -> 16; no Nerd Font required.
- Every screen gets VHS screenshots for review and README. Motion is short, eases out and must carry meaning.

## Git

- Commit messages must not include Co-Authored-By, "Generated with Claude Code", Claude-Session, or any AI attribution trailer.

## Agent skills

### Issue tracker

Issues and specs live in GitHub Issues for knnedy/procstream (via `gh`). See `docs/agents/issue-tracker.md`.

### Domain docs

Single-context: one `GLOSSARY.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.
