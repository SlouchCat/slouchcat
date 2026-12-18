package xtream

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Value is one field of an Xtream answer read tolerantly (concept 31 section 10.2): a number, a
// text, a boolean or null all read; a missing or null field is unknown («unbekannt»).
type Value struct {
	s   string
	set bool
}

// UnmarshalJSON reads a number, a string, a boolean or null; an object or an array counts as
// unknown, never as an error, so one odd field does not lose the whole answer.
func (v *Value) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*v = Value{}
	switch {
	case len(b) == 0 || bytes.Equal(b, []byte("null")):
	case b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err == nil {
			*v = Value{s: strings.TrimSpace(s), set: true}
		}
	case b[0] == '{' || b[0] == '[':
	default: // a number or true/false, as written
		*v = Value{s: string(b), set: true}
	}
	return nil
}

// Known says whether the field had a value other than null or an empty text.
func (v Value) Known() bool { return v.set && v.s != "" }

// String is the value as text, "" when unknown.
func (v Value) String() string { return v.s }

// Int is the value as an integer: a number, a numeric text («5», «5.0») or a boolean (1/0);
// ok is false when unknown or not a number.
func (v Value) Int() (int64, bool) {
	if !v.Known() {
		return 0, false
	}
	switch v.s {
	case "true":
		return 1, true
	case "false":
		return 0, true
	}
	if n, err := strconv.ParseInt(v.s, 10, 64); err == nil {
		return n, true
	}
	if f, err := strconv.ParseFloat(v.s, 64); err == nil && f >= -1<<53 && f <= 1<<53 {
		return int64(f), true
	}
	return 0, false
}

// List is a JSON array read tolerantly: an object with numbered keys («{"0": …, "1": …}») reads as
// a list in the order of its keys, null as an empty list, and an element that is no object of T
// is skipped (section 10.2).
type List[T any] []T

// UnmarshalJSON reads an array, an object or null.
func (l *List[T]) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*l = nil
	var raws []json.RawMessage
	switch {
	case len(b) == 0 || bytes.Equal(b, []byte("null")):
		return nil
	case b[0] == '[':
		if err := json.Unmarshal(b, &raws); err != nil {
			return nil
		}
	case b[0] == '{':
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return nil
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int {
			na, ea := strconv.Atoi(a)
			nb, eb := strconv.Atoi(b)
			switch {
			case ea == nil && eb == nil:
				return na - nb
			case ea == nil:
				return -1
			case eb == nil:
				return 1
			}
			return strings.Compare(a, b)
		})
		for _, k := range keys {
			raws = append(raws, m[k])
		}
	default:
		return nil
	}
	out := make(List[T], 0, len(raws))
	for _, r := range raws {
		r = bytes.TrimSpace(r)
		if len(r) == 0 || r[0] != '{' {
			continue
		}
		var t T
		if err := json.Unmarshal(r, &t); err != nil {
			continue
		}
		out = append(out, t)
	}
	*l = out
	return nil
}
