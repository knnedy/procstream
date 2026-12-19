package draw

import "testing"

func TestStringReusesOnlyUntouchedRows(t *testing.T) {
	c := New(6, 3)
	c.Text(0, 0, 6, "top", Style{}, "")
	c.Text(0, 2, 6, "low", Style{Attr: Bold}, "")
	first := c.String()
	c.Text(0, 1, 6, "mid", Style{}, "")
	if got := c.String(); got == first || got != fresh(c) {
		t.Fatalf("a written row renders again:\n%q\nwant\n%q", got, fresh(c))
	}
	c.Clear(Rect{X: 0, Y: 2, W: 6, H: 1})
	c.Map(Rect{X: 0, Y: 0, W: 6, H: 1}, func(s Style) Style { s.Attr = Faint; return s })
	if got := c.String(); got != fresh(c) {
		t.Fatalf("clear and map render their rows again:\n%q\nwant\n%q", got, fresh(c))
	}
	c.Reset(4, 2)
	if got := c.String(); got != "    \n    " {
		t.Fatalf("reset forgets every row: %q", got)
	}
}

// fresh renders c from scratch, as String did before rows were kept.
func fresh(c *Canvas) string {
	d := New(c.W, c.H)
	d.Draw(0, 0, c)
	return d.String()
}
