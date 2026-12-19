package draw

import (
	"testing"

	"github.com/knnedy/procstream/internal/theme"
)

func TestPanelFramesTitlesAndFills(t *testing.T) {
	c := New(24, 4)
	p := Panel{Border: dark.Border, Fill: dark.Panel,
		Title: []Seg{{"1", Style{FG: dark.Muted}}, {" CPU", Style{FG: dark.Accent, Attr: Bold}}},
		Right: []Seg{{"14:03", Style{FG: dark.Time}}}}
	p.Draw(c, Rect{0, 0, 24, 4}, g)
	c.Text(2, 1, 10, "82%", Style{FG: dark.FG}, "")
	want(t, c,
		"╭─ 1 CPU ────── 14:03 ─╮",
		"│ 82%                  │",
		"│                      │",
		"╰──────────────────────╯")
	if !sameColor(c.At(3, 1).BG, dark.Panel) {
		t.Fatal("text drawn on a panel must keep the panel fill")
	}
	if !sameColor(c.At(0, 0).BG, dark.Panel) {
		t.Fatal("the border sits on the fill too")
	}
}

func TestPanelDropsRightFactsWhenNarrow(t *testing.T) {
	c := New(10, 2)
	Panel{Border: dark.Border, Title: []Seg{{"DISK", Style{}}}, Right: []Seg{{"a long fact", Style{}}}}.Draw(c, Rect{0, 0, 10, 2}, g)
	want(t, c, "╭─ DISK ─╮", "╰────────╯")
}

func TestBigDigits(t *testing.T) {
	c := New(12, 3)
	end := Big(c, 0, 0, "82", dark.Accent, g)
	want(t, c,
		"█▀█ ▀▀█     ",
		"█▀█ █▀▀     ",
		"▀▀▀ ▀▀▀     ")
	if end != 7 || BigWidth("82") != 7 {
		t.Fatalf("end %d width %d, want 7", end, BigWidth("82"))
	}
	c = New(9, 3)
	Big(c, 0, 0, "6.1", dark.Mem, g)
	want(t, c, "█▀▀   ▄█ ", "█▀█    █ ", "▀▀▀ ▀ ▀▀▀")
	ascii := theme.GlyphsFor(false)
	c = New(3, 3)
	Big(c, 0, 0, "7", dark.FG, ascii)
	want(t, c, "###", "  #", "  #")
}

func TestKeycap(t *testing.T) {
	c := New(20, 1)
	x := Keycap(c, 0, 0, 20, "x", "kill", dark)
	want(t, c, " x  kill            ")
	if x != 10 || !sameColor(c.At(1, 0).BG, dark.Track) || c.At(1, 0).Attr&Bold == 0 {
		t.Fatalf("x=%d key style %+v", x, c.At(1, 0).Style)
	}
	mono := theme.New(theme.Dark, theme.NoColor, true)
	c = New(10, 1)
	Keycap(c, 0, 0, 10, "q", "quit", mono)
	if c.At(1, 0).Attr&Reverse == 0 {
		t.Fatal("without colour the key is reversed")
	}
}

func TestVBarFillsFromTheBottom(t *testing.T) {
	c := New(5, 2)
	VBar(c, Rect{0, 0, 2, 2}, 0.75, g, dark.Accent, dark.Faint)
	VBar(c, Rect{3, 0, 2, 2}, 0, g, dark.Accent, dark.Faint)
	want(t, c, "▄▄   ", "██ ▁▁")
	if !sameColor(c.At(3, 1).FG, dark.Faint) {
		t.Fatal("an empty bar keeps a faint baseline")
	}
}
