package metric

import (
	"encoding/json"
	"testing"
)

func TestZeroValueIsUnavailable(t *testing.T) {
	var v Value
	if v.OK() {
		t.Fatal("zero Value must be unavailable, or a missing measurement would read as 0")
	}
	if v.Reason() == "" {
		t.Fatal("unavailable value needs a reason for the UI")
	}
}

func TestOfAndUnavailable(t *testing.T) {
	if got, ok := Of(0).Get(); !ok || got != 0 {
		t.Fatalf("Of(0) = %v, %v; a real zero must stay available", got, ok)
	}
	u := Unavailable("needs root")
	if u.OK() || u.Reason() != "needs root" {
		t.Fatalf("Unavailable = %v", u)
	}
	if u.Or(-1) != -1 {
		t.Fatal("Or must return the default when unavailable")
	}
	if u.String() != "n/a (needs root)" {
		t.Fatalf("String = %q", u.String())
	}
}

func TestSubPropagatesUnavailable(t *testing.T) {
	if got, _ := Of(5).Sub(Of(3)).Get(); got != 2 {
		t.Fatalf("5-3 = %v", got)
	}
	if Of(5).Sub(Unavailable("x")).OK() || Unavailable("x").Sub(Of(1)).OK() {
		t.Fatal("subtracting an unavailable value must stay unavailable")
	}
}

func TestJSONKeepsUnavailable(t *testing.T) {
	for _, in := range []Value{Of(0), Of(1.5), Unavailable("needs root")} {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var out Value
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if out != in {
			t.Fatalf("%s round-tripped to %v", b, out)
		}
	}
}
