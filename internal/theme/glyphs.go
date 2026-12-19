package theme

// Glyphs are every non-letter character the TUI draws, with an ASCII set for
// non-UTF-8 locales. No Nerd Font glyphs.
type Glyphs struct {
	Unicode bool

	// Eighths[i] fills (i+1)/8 of a cell from the bottom; Eighths[7] is a full cell.
	Eighths [8]string
	Lefts   [7]string // meters: Lefts[i] fills (i+1)/8 of a cell from the left; empty in ASCII
	Shades  [4]string // heat strip without colour, light to full
	HalfTop string    // heat strip: fg = core i, bg = core i+1
	Select  string    // left edge of the selected row

	Started, Exited, Cursor, CursorLine string
	TreeMid, TreeLast, TreePipe         string // process tree branches
	LaneRule, Rule, RewindRule          string
	TL, TR, BL, BR, H, V                string // overlay frames

	Live, Back, Collapsed, Expanded, SortDesc, SortAsc, Ellipsis, Dot string
}

// GlyphsFor returns the Unicode set, or ASCII when unicode is false.
func GlyphsFor(unicode bool) Glyphs {
	if unicode {
		return Glyphs{
			Unicode: true,
			Eighths: [8]string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"},
			Lefts:   [7]string{"▏", "▎", "▍", "▌", "▋", "▊", "▉"},
			Shades:  [4]string{"░", "▒", "▓", "█"},
			HalfTop: "▀", Select: "▌",
			Started: "▲", Exited: "▼", Cursor: "◆", CursorLine: "│",
			TreeMid: "├", TreeLast: "└", TreePipe: "│",
			LaneRule: "┄", Rule: "─", RewindRule: "━",
			TL: "╭", TR: "╮", BL: "╰", BR: "╯", H: "─", V: "│",
			Live: "●", Back: "◂", Collapsed: "▸", Expanded: "▾", SortDesc: "▾", SortAsc: "▴",
			Ellipsis: "…", Dot: "·",
		}
	}
	return Glyphs{
		Eighths: [8]string{"_", "_", ".", "-", "=", "+", "*", "#"},
		Shades:  [4]string{".", ":", "=", "#"},
		HalfTop: "#", Select: ">",
		Started: "^", Exited: "v", Cursor: "*", CursorLine: "|",
		TreeMid: "|", TreeLast: "`", TreePipe: "|",
		LaneRule: "-", Rule: "-", RewindRule: "=",
		TL: "+", TR: "+", BL: "+", BR: "+", H: "-", V: "|",
		Live: "*", Back: "<", Collapsed: ">", Expanded: "v", SortDesc: "v", SortAsc: "^",
		Ellipsis: "~", Dot: "-",
	}
}
