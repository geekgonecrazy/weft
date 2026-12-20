package weft

import (
	"encoding/json"
	"strings"
	"testing"
)

func mustExpr(t *testing.T, s string) *GuardExpr {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var e GuardExpr
	if err := dec.Decode(&e); err != nil {
		t.Fatalf("decode guard: %v", err)
	}
	return &e
}

func TestEvalGuard(t *testing.T) {
	guardBindings := map[string]any{
		"d": map[string]any{
			"a":     json.Number("7"),
			"s":     "hello",
			"flag":  true,
			"items": []any{"x", "y"},
			"deep":  map[string]any{"list": []any{map[string]any{"v": json.Number("1")}}},
		},
	}

	cases := []struct {
		name       string
		expr       string
		bindings   map[string]any
		wantPassed bool
		wantReason string // substring, empty = expect no reason (or "evaluated false")
	}{
		{
			name:       "eq numbers true",
			expr:       `{"op":"eq","args":[{"op":"lit","value":1},{"op":"lit","value":1}]}`,
			wantPassed: true,
		},
		{
			name:       "eq numbers false",
			expr:       `{"op":"eq","args":[{"op":"lit","value":1},{"op":"lit","value":2}]}`,
			wantPassed: false,
			wantReason: "guard evaluated false",
		},
		{
			name:       "eq cross-type is type error",
			expr:       `{"op":"eq","args":[{"op":"lit","value":1},{"op":"lit","value":"1"}]}`,
			wantPassed: false,
			wantReason: "type mismatch",
		},
		{
			name:       "neq true",
			expr:       `{"op":"neq","args":[{"op":"lit","value":1},{"op":"lit","value":2}]}`,
			wantPassed: true,
		},
		{
			name:       "lt numbers",
			expr:       `{"op":"lt","args":[{"op":"lit","value":1},{"op":"lit","value":2}]}`,
			wantPassed: true,
		},
		{
			name:       "gt strings lexicographic",
			expr:       `{"op":"gt","args":[{"op":"lit","value":"b"},{"op":"lit","value":"a"}]}`,
			wantPassed: true,
		},
		{
			name:       "lte string vs number type error",
			expr:       `{"op":"lte","args":[{"op":"lit","value":"a"},{"op":"lit","value":1}]}`,
			wantPassed: false,
			wantReason: "type mismatch",
		},
		{
			name:       "and all true",
			expr:       `{"op":"and","args":[{"op":"lit","value":true},{"op":"lit","value":true}]}`,
			wantPassed: true,
		},
		{
			name:       "and with false",
			expr:       `{"op":"and","args":[{"op":"lit","value":true},{"op":"lit","value":false}]}`,
			wantPassed: false,
			wantReason: "guard evaluated false",
		},
		{
			name:       "and propagates type error",
			expr:       `{"op":"and","args":[{"op":"lit","value":true},{"op":"eq","args":[{"op":"lit","value":1},{"op":"lit","value":"x"}]}]}`,
			wantPassed: false,
			wantReason: "type mismatch",
		},
		{
			name:       "or finds true",
			expr:       `{"op":"or","args":[{"op":"lit","value":false},{"op":"lit","value":true}]}`,
			wantPassed: true,
		},
		{
			name:       "not literal",
			expr:       `{"op":"not","args":[{"op":"lit","value":false}]}`,
			wantPassed: true,
		},
		{
			name:       "not propagates type error",
			expr:       `{"op":"not","args":[{"op":"eq","args":[{"op":"lit","value":1},{"op":"lit","value":"x"}]}]}`,
			wantPassed: false,
			wantReason: "type mismatch",
		},
		{
			name:       "get nested path with assertion",
			expr:       `{"op":"eq","args":[{"op":"get","path":"d.a","as":"number"},{"op":"lit","value":7}]}`,
			bindings:   guardBindings,
			wantPassed: true,
		},
		{
			name:       "get through array index",
			expr:       `{"op":"eq","args":[{"op":"get","path":"d.deep.list.0.v","as":"number"},{"op":"lit","value":1}]}`,
			bindings:   guardBindings,
			wantPassed: true,
		},
		{
			name:       "get missing path",
			expr:       `{"op":"eq","args":[{"op":"get","path":"d.zzz"},{"op":"lit","value":7}]}`,
			bindings:   guardBindings,
			wantPassed: false,
			wantReason: "path not found",
		},
		{
			name:       "get assertion mismatch",
			expr:       `{"op":"eq","args":[{"op":"get","path":"d.a","as":"string"},{"op":"lit","value":7}]}`,
			bindings:   guardBindings,
			wantPassed: false,
			wantReason: "asserted string",
		},
		{
			name:       "get unknown binding",
			expr:       `{"op":"eq","args":[{"op":"get","path":"ghost.x"},{"op":"lit","value":7}]}`,
			bindings:   guardBindings,
			wantPassed: false,
			wantReason: "path not found: ghost.x",
		},
		{
			name:       "exists true",
			expr:       `{"op":"exists","args":[{"op":"get","path":"d.s"}]}`,
			bindings:   guardBindings,
			wantPassed: true,
		},
		{
			name:       "exists false",
			expr:       `{"op":"exists","args":[{"op":"get","path":"d.zzz"}]}`,
			bindings:   guardBindings,
			wantPassed: false,
		},
		{
			name:       "exists with failed assertion is false",
			expr:       `{"op":"exists","args":[{"op":"get","path":"d.a","as":"string"}]}`,
			bindings:   guardBindings,
			wantPassed: false,
		},
		{
			name:       "in allowlist",
			expr:       `{"op":"in","args":[{"op":"lit","value":2},{"op":"lit","value":[1,2,3]}]}`,
			wantPassed: true,
		},
		{
			name:       "in via getter",
			expr:       `{"op":"in","args":[{"op":"lit","value":"x"},{"op":"get","path":"d.items"}]}`,
			bindings:   guardBindings,
			wantPassed: true,
		},
		{
			name:       "in different type is just not a member",
			expr:       `{"op":"in","args":[{"op":"lit","value":"x"},{"op":"lit","value":[1,2]}]}`,
			wantPassed: false,
			wantReason: "guard evaluated false",
		},
		{
			name:       "in non-array is type error",
			expr:       `{"op":"in","args":[{"op":"lit","value":1},{"op":"lit","value":5}]}`,
			wantPassed: false,
			wantReason: "array",
		},
		{
			name:       "unknown op",
			expr:       `{"op":"wtf","args":[]}`,
			wantPassed: false,
			wantReason: "unknown op",
		},
		{
			name:       "bad arity",
			expr:       `{"op":"eq","args":[{"op":"lit","value":1}]}`,
			wantPassed: false,
			wantReason: "exactly two arguments",
		},
		{
			name:       "top-level non-bool",
			expr:       `{"op":"get","path":"d.a"}`,
			bindings:   guardBindings,
			wantPassed: false,
			wantReason: "does not evaluate to a boolean",
		},
		{
			name:       "null equals null",
			expr:       `{"op":"eq","args":[{"op":"get","path":"d.n"},{"op":"lit","value":null}]}`,
			bindings:   map[string]any{"d": map[string]any{"n": nil}},
			wantPassed: false, // lit null is rejected statically-shaped at runtime
			wantReason: "lit node without a value",
		},
		{
			name:       "float64 bindings also work",
			expr:       `{"op":"eq","args":[{"op":"get","path":"x"},{"op":"lit","value":5}]}`,
			bindings:   map[string]any{"x": 5.0},
			wantPassed: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := EvalGuard(mustExpr(t, tc.expr), tc.bindings)
			if got.Passed != tc.wantPassed {
				t.Fatalf("passed: want %v, got %v (reason %q)", tc.wantPassed, got.Passed, got.Reason)
			}
			if tc.wantReason != "" && !strings.Contains(got.Reason, tc.wantReason) {
				t.Fatalf("reason: want substring %q, got %q", tc.wantReason, got.Reason)
			}
		})
	}
}

func TestEvalGuardNilIsTrue(t *testing.T) {
	if got := EvalGuard(nil, map[string]any{}); !got.Passed {
		t.Errorf("nil guard should pass, got %+v", got)
	}
}

// The evaluator must be total: never panic on arbitrary junk trees.
func TestEvalGuardTotality(t *testing.T) {
	junk := []*GuardExpr{
		nil,
		{},
		{Op: "eq"},
		{Op: "and"},
		{Op: "get", Path: "x"},
		{Op: "in", Args: []*GuardExpr{{Op: "lit", Value: 1}, {Op: "lit", Value: "arr"}}},
		{Op: "not", Args: []*GuardExpr{nil}},
		{Op: "gt", Args: []*GuardExpr{{Op: "get", Path: "a.b.c.d"}, {Op: "lit", Value: true}}},
	}
	for i, e := range junk {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("junk[%d] panicked: %v", i, r)
				}
			}()
			EvalGuard(e, map[string]any{"a": map[string]any{"b": 1}})
		}()
	}
}

// JSON-text tokens: paths can descend into JSON carried in a string token.
func TestGetPathJSONString(t *testing.T) {
	v := map[string]any{"results": `{"messages":[{"id":"40117"},{"id":"40095"}],"nextOffset":50}`}
	got, ok := getPath(v, "results.messages.1.id")
	if !ok || got != "40095" {
		t.Fatalf("want 40095, got %v (ok=%v)", got, ok)
	}
	if _, ok := getPath(v, "results.messages.5.id"); ok {
		t.Fatal("out-of-range index should miss")
	}
	if _, ok := getPath(v, "results.notJson"); ok {
		t.Fatal("missing key should miss")
	}
	if got, ok := getPath("plain string", "x"); ok {
		t.Fatalf("non-JSON string should not resolve, got %v", got)
	}
}
