// Package metric holds measurements that may be unavailable, so no layer ever fakes a zero.
package metric

import (
	"encoding/json"
	"strconv"
)

// Value is a number, or the reason it is unavailable on this OS or at this moment.
// The zero Value is unavailable with no reason; use Of or Unavailable to be explicit.
type Value struct {
	v   float64
	ok  bool
	why string
}

// Of returns an available value.
func Of(v float64) Value { return Value{v: v, ok: true} }

// Unavailable returns a value that could not be measured, with a short reason for the UI.
func Unavailable(why string) Value { return Value{why: why} }

// Get returns the number and whether it is available.
func (v Value) Get() (float64, bool) { return v.v, v.ok }

// OK reports whether the value is available.
func (v Value) OK() bool { return v.ok }

// Reason says why the value is unavailable; it is empty for available values.
func (v Value) Reason() string {
	if v.ok {
		return ""
	}
	if v.why == "" {
		return "not measured"
	}
	return v.why
}

// Or returns the number, or def when unavailable; use it only for arithmetic, never for display.
func (v Value) Or(def float64) float64 {
	if v.ok {
		return v.v
	}
	return def
}

func (v Value) String() string {
	if !v.ok {
		return "n/a (" + v.Reason() + ")"
	}
	return strconv.FormatFloat(v.v, 'f', -1, 64)
}

// Sub returns v - o, unavailable if either side is.
func (v Value) Sub(o Value) Value {
	if !v.ok {
		return v
	}
	if !o.ok {
		return o
	}
	return Of(v.v - o.v)
}

type wire struct {
	V  *float64 `json:"v,omitempty"`
	NA string   `json:"na,omitempty"`
}

// MarshalJSON writes {"v":1.5} or {"na":"reason"}, so recordings keep unavailability.
func (v Value) MarshalJSON() ([]byte, error) {
	if v.ok {
		return json.Marshal(wire{V: &v.v})
	}
	return json.Marshal(wire{NA: v.Reason()})
}

func (v *Value) UnmarshalJSON(b []byte) error {
	var w wire
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	if w.V != nil {
		*v = Of(*w.V)
	} else {
		*v = Unavailable(w.NA)
	}
	return nil
}
