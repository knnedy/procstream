# Contributing to ProcStream

Thanks for helping. ProcStream is still before 1.0 and moves quickly, so please open an issue
before you start anything bigger than a small fix.

## Get started

You need Go 1.27 or newer, and nothing else to build and run:

```bash
git clone https://github.com/knnedy/procstream.git
cd procstream
make build                    # bin/procstream
./bin/procstream --demo       # a made-up laptop: safe to press every key
```

| Command | Does |
| --- | --- |
| `make run` | build, then run on this machine |
| `make check` | format, vet, tests, and macOS and Windows builds; run it before every commit |
| `make test` | vet, and tests with the race detector (needs a C compiler) |
| `make golden` | rewrite the golden screens after a UI change you meant to make |
| `make shots` | screenshots in every colour mode (needs [VHS](https://github.com/charmbracelet/vhs) and ttyd) |

On Windows, run the `go` commands from the [Makefile](Makefile) directly.

## How it fits together

```
cmd/procstream/       flags, doctor, piped output, wiring
internal/
  collector/          reads the OS: one interface, with a file per OS where they differ
  engine/             samples on a timer, keeps the history that rewind reads
  tui/                the screens (Bubble Tea v2)
    draw/             the cell canvas, charts and panels
  theme/              every colour and glyph
  procctl/            kill, signals and priority
  settings/           the remembered settings file
  metric/             a number, or the reason there isn't one
  demo/               the made-up laptop behind --demo and the golden screens
  update/             procstream update
scripts/vhs/          tapes for the screenshots
```

Data goes one way: collector, then engine, then TUI. Build a new reading in that order too.

## Rules

- **No cgo, ever.** Every release is one pure Go binary.
- **Never fake a zero.** A reading an OS can't give is `metric.Unavailable("why")`, and the
  screen says so. `Value.Or(0)` is for arithmetic, never for display.
- **Stay light.** Sample only what the visible screen needs. If you touch sampling or drawing,
  give the CPU use before and after in the pull request.
- **Kill nothing by surprise.** Ending, signalling or renicing a process always asks first, and
  root's or the system's need a typed `yes`.
- **Tests never touch the real machine's processes or clipboard.** Use the demo laptop or a fake.
- **Comments are two lines at most,** and say why, not what.

ProcStream is a terminal app only. A web dashboard, a daemon, an API and alerts are out of scope.

## Changing the screen

[DESIGN.md](DESIGN.md) holds every visual rule. Update it in the same pull request, before the code.

- Colours and glyphs come from `internal/theme`, never written into a screen.
- It must work at 80x24, in truecolor, 256 and 16 colours and with `NO_COLOR`, and need no Nerd Font.
- Everything the mouse can do, the keyboard can do too.
- Golden screens are Linux only. If they fail, run `make golden` on Linux and check that the diff
  shows only what you meant to change.
- Take screenshots with `--demo`. Your own process list can show private names, paths and tokens.

## Pull requests

1. Fork the repo and branch from `main`.
2. Keep to one feature or fix, with a test for it.
3. Use [conventional commits](https://www.conventionalcommits.org), such as
   `fix(tui): dragging the history to its newest end returns to live`. Release notes are built from them.
4. Run `make check`.
5. Say what changed and why, and which systems you tried it on. Add a screenshot if it can be seen.

CI runs the tests and the real binary on Linux, macOS and Windows. Checks on real macOS and
Windows machines are especially welcome, as most development happens on Linux.

## Report a bug

[Open an issue](https://github.com/knnedy/procstream/issues) with:

- what you expected, what happened, and how to repeat it;
- the output of `procstream doctor`, which gives the version, the system and what can't be read;
- your terminal's name, if it is about how something looks or a key that does nothing.

Check screenshots and pasted text for anything private first.

**Security problems:** please don't open a public issue. Use
[private reporting](https://github.com/knnedy/procstream/security/advisories/new) instead.

## Suggest a feature

Open an issue about the problem you want solved, before writing code. That way nobody spends time
on something that doesn't fit.

## License

By contributing, you agree that your work is licensed under the project's [MIT License](LICENSE).
