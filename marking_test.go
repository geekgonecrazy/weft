package weft

import "testing"

func TestMarkingCounts(t *testing.T) {
	m := Marking{Tokens: map[string][]Token{
		"a":     {{Type: TypeString, Value: "x"}, {Type: TypeString, Value: "y"}},
		"empty": nil,
		"b":     {{Type: TypeNumber, Value: 1}},
	}}
	got := m.Counts()
	if len(got) != 2 || got["a"] != 2 || got["b"] != 1 {
		t.Fatalf("unexpected counts: %v", got)
	}
	if _, ok := got["empty"]; ok {
		t.Fatalf("empty place should be omitted: %v", got)
	}
	// Counts is a copy: mutating it must not touch the marking.
	got["a"] = 99
	if m.Count("a") != 2 {
		t.Fatalf("Counts aliased the marking")
	}
}
