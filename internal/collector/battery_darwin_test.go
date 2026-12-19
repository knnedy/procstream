package collector

import "testing"

func TestParsePmset(t *testing.T) {
	b := parsePmset("Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1234)\t84%; discharging; 3:12 remaining present: true\n")
	if b == nil || b.Percent != 84 || b.State != Discharging {
		t.Fatalf("%+v", b)
	}
	if l, _ := b.Left.Get(); l != 3*3600+12*60 {
		t.Errorf("left %v", l)
	}
	if parsePmset("Now drawing from 'AC Power'\n") != nil {
		t.Error("a desktop Mac has no battery")
	}
}
