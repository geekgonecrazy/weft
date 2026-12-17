package weft

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const baseDefJSON = `{
  "schema": "weft.workflow.v1",
  "name": "base",
  "inputs": [{"name": "task", "type": "object", "required": true}],
  "places": [
    {"id": "task", "type": "object"},
    {"id": "result", "type": "object"}
  ],
  "transitions": [
    {"id": "run", "in": [{"place": "task"}], "out": [{"place": "result"}],
     "effect": {"kind": "tool", "tool": "search"}}
  ]
}`

func TestValidate(t *testing.T) {
	cases := []struct {
		name     string
		json     string
		want     []ErrorCode // hard errors that must be present
		wantWarn []ErrorCode // warnings that must be present
		opts     ValidateOpts
	}{
		{
			name: "valid base",
			json: baseDefJSON,
		},
		{
			name: "wrong schema tag",
			json: replace(baseDefJSON, `"weft.workflow.v1"`, `"weft.workflow.v2"`),
			want: []ErrorCode{ErrSchema},
		},
		{
			name: "unknown top-level field",
			json: replace(baseDefJSON, `"schema": "weft.workflow.v1"`, `"bogus": 1, "schema": "weft.workflow.v1"`),
			want: []ErrorCode{ErrParse},
		},
		{
			name: "unknown field nested in a place",
			json: replace(baseDefJSON, `{"id": "task", "type": "object"}`, `{"id": "task", "type": "object", "color": "red"}`),
			want: []ErrorCode{ErrParse},
		},
		{
			name: "no places",
			json: `{"schema":"weft.workflow.v1","places":[],"transitions":[{"id":"t","in":[],"effect":{"kind":"noop"}}]}`,
			want: []ErrorCode{ErrEmpty, ErrArcNoInput, ErrUnreachable, ErrNoSink},
		},
		{
			name: "no transitions",
			json: `{"schema":"weft.workflow.v1","places":[{"id":"a","type":"string"}],"transitions":[]}`,
			want: []ErrorCode{ErrEmpty, ErrUnproducible, ErrNoSink},
		},
		{
			name: "duplicate place id",
			json: replace(baseDefJSON, `{"id": "result", "type": "object"}`, `{"id": "task", "type": "object"}`),
			want: []ErrorCode{ErrDuplicateID},
		},
		{
			name: "duplicate transition id",
			json: replace(baseDefJSON,
				`{"id": "run", "in": [{"place": "task"}], "out": [{"place": "result"}],
     "effect": {"kind": "tool", "tool": "search"}}`,
				`{"id": "run", "in": [{"place": "task"}], "out": [{"place": "result"}], "effect": {"kind": "noop"}},
    {"id": "run", "in": [{"place": "task"}], "out": [{"place": "result"}], "effect": {"kind": "noop"}}`),
			want: []ErrorCode{ErrDuplicateID},
		},
		{
			name: "bad place id",
			json: replace(baseDefJSON, `"id": "task", "type": "object"`, `"id": "9task", "type": "object"`),
			want: []ErrorCode{ErrBadID},
		},
		{
			name: "bad transition id",
			json: replace(baseDefJSON, `"id": "run"`, `"id": "9run"`),
			want: []ErrorCode{ErrBadID},
		},
		{
			name: "input arc to unknown place",
			json: replace(baseDefJSON, `{"place": "task"}]`, `{"place": "nope"}]`),
			want: []ErrorCode{ErrUnknownPlace},
		},
		{
			name: "output arc to unknown place",
			json: replace(baseDefJSON, `{"place": "result"}]`, `{"place": "nope"}]`),
			want: []ErrorCode{ErrUnknownPlace},
		},
		{
			name: "transition without input arcs",
			json: replace(baseDefJSON, `"in": [{"place": "task"}]`, `"in": []`),
			want: []ErrorCode{ErrArcNoInput, ErrUnreachable, ErrUnproducible},
		},
		{
			name: "output arc type mismatch",
			json: replace(baseDefJSON, `{"place": "result"}`, `{"place": "result", "type": "string"}`),
			want: []ErrorCode{ErrTypeMismatch},
		},
		{
			name: "output arc unknown type spelling",
			json: replace(baseDefJSON, `{"place": "result"}`, `{"place": "result", "type": "float"}`),
			want: []ErrorCode{ErrBadType},
		},
		{
			name: "noop output arc without from or value",
			json: replace(baseDefJSON, `{"kind": "tool", "tool": "search"}`, `{"kind": "noop"}`),
			want: []ErrorCode{ErrOutputArc},
		},
		{
			name: "output arc with both from and value",
			json: replace(baseDefJSON, `{"place": "result"}`, `{"place": "result", "from": "task", "value": {"x": 1}}`),
			want: []ErrorCode{ErrOutputArc},
		},
		{
			name: "output arc from unknown binding",
			json: replace(baseDefJSON, `{"place": "result"}`, `{"place": "result", "from": "ghost"}`),
			want: []ErrorCode{ErrOutputArc},
		},
		{
			name: "output arc path without from",
			json: replace(baseDefJSON, `{"place": "result"}`, `{"place": "result", "path": "a.b"}`),
			want: []ErrorCode{ErrOutputArc},
		},
		{
			name: "guard unknown op",
			json: withGuard(baseDefJSON, `{"op": "wtf", "args": []}`),
			want: []ErrorCode{ErrGuard},
		},
		{
			name: "guard bad arity",
			json: withGuard(baseDefJSON, `{"op": "eq", "args": [{"op": "lit", "value": 1}]}`),
			want: []ErrorCode{ErrGuard},
		},
		{
			name: "guard unknown binding",
			json: withGuard(baseDefJSON, `{"op": "eq", "args": [{"op": "get", "path": "ghost.x"}, {"op": "lit", "value": 1}]}`),
			want: []ErrorCode{ErrGuardBinding},
		},
		{
			name: "guard and with bare get argument",
			json: withGuard(baseDefJSON, `{"op": "and", "args": [{"op": "get", "path": "task.x"}]}`),
			want: []ErrorCode{ErrGuard},
		},
		{
			name: "guard in with non-array allowlist",
			json: withGuard(baseDefJSON, `{"op": "in", "args": [{"op": "lit", "value": 1}, {"op": "lit", "value": 5}]}`),
			want: []ErrorCode{ErrGuard},
		},
		{
			name: "guard literal without value",
			json: withGuard(baseDefJSON, `{"op": "eq", "args": [{"op": "lit"}, {"op": "lit", "value": 1}]}`),
			want: []ErrorCode{ErrGuard},
		},
		{
			name: "guard single-segment assertion contradicts place type",
			json: withGuard(baseDefJSON, `{"op": "get", "path": "task", "as": "number"}`),
			want: []ErrorCode{ErrTypeMismatch},
		},
		{
			name: "input pattern references foreign binding",
			json: replace(baseDefJSON, `"in": [{"place": "task"}]`,
				`"in": [{"place": "task", "pattern": {"op": "get", "path": "ghost.x"}}]`),
			want: []ErrorCode{ErrGuardBinding},
		},
		{
			name: "unproducible place",
			json: replace(baseDefJSON, `{"id": "result", "type": "object"}`,
				`{"id": "result", "type": "object"}, {"id": "orphan", "type": "string"}`),
			want: []ErrorCode{ErrUnproducible},
		},
		{
			name: "no sink place",
			json: `{
        "schema": "weft.workflow.v1",
        "inputs": [{"name": "task", "type": "string", "required": true}],
        "places": [
          {"id": "task", "type": "string"},
          {"id": "mid", "type": "string"}
        ],
        "transitions": [
          {"id": "t1", "in": [{"place": "task"}], "out": [{"place": "mid", "from": "task"}], "effect": {"kind": "noop"}},
          {"id": "t2", "in": [{"place": "mid"}], "out": [{"place": "task", "from": "mid"}], "effect": {"kind": "noop"}}
        ],
        "budget": {"max_firings": 5}
      }`,
			want: []ErrorCode{ErrNoSink},
		},
		{
			name: "unguarded cycle without budget is an error",
			json: cycleDef(``),
			want: []ErrorCode{ErrUnboundedCycle},
		},
		{
			name: "cycle with budget is fine",
			json: cycleDef(`"budget": {"max_firings": 10},`),
			want: nil,
		},
		{
			name:     "guarded cycle without budget is a warning only",
			json:     cycleDefGuarded(``),
			wantWarn: []ErrorCode{ErrUnboundedCycle},
		},
		{
			name: "negative budget",
			json: replace(baseDefJSON, "  ]\n}", "  ],\n  \"budget\": {\"max_firings\": -1}\n}"),
			want: []ErrorCode{ErrBadBudget},
		},
		{
			name: "tool effect without a tool name",
			json: replace(baseDefJSON, `"tool": "search"`, `"tool": ""`),
			want: []ErrorCode{ErrEffect},
		},
		{
			name: "gate effect without a gate id",
			json: replace(baseDefJSON, `{"kind": "tool", "tool": "search"}`,
				`{"kind": "gate"}`),
			want: []ErrorCode{ErrEffect, ErrOutputArc},
		},
		{
			name: "subworkflow effect without a cid",
			json: replace(baseDefJSON, `{"kind": "tool", "tool": "search"}`,
				`{"kind": "subworkflow"}`),
			want: []ErrorCode{ErrEffect},
		},
		{
			name: "unknown effect kind",
			json: replace(baseDefJSON, `{"kind": "tool", "tool": "search"}`,
				`{"kind": "macro"}`),
			want: []ErrorCode{ErrEffect},
		},
		{
			name: "injected known-tools rejects the tool",
			json: baseDefJSON,
			opts: ValidateOpts{KnownTools: func(name string) error {
				return fmt.Errorf("no such tool %q", name)
			}},
			want: []ErrorCode{ErrUnknownTool},
		},
		{
			name: "injected known-tools accepts the tool",
			json: baseDefJSON,
			opts: ValidateOpts{KnownTools: func(name string) error {
				if name != "search" {
					return errors.New("nope")
				}
				return nil
			}},
			want: nil,
		},
		{
			name: "input without a place",
			json: replace(baseDefJSON, `{"id": "task", "type": "object"},`, ``),
			want: []ErrorCode{ErrInputPlace, ErrUnknownPlace, ErrUnreachable, ErrUnproducible, ErrNoSink},
		},
		{
			name: "input type contradicts its place",
			json: replace(baseDefJSON, `{"name": "task", "type": "object"`, `{"name": "task", "type": "string"`),
			want: []ErrorCode{ErrTypeMismatch},
		},
		{
			name: "input with unknown type spelling",
			json: replace(baseDefJSON, `{"name": "task", "type": "object"`, `{"name": "task", "type": "float"`),
			want: []ErrorCode{ErrBadType},
		},
		{
			name: "duplicate binding labels on one transition",
			json: replace(baseDefJSON, `"in": [{"place": "task"}]`,
				`"in": [{"place": "task"}, {"place": "task"}]`),
			want: []ErrorCode{ErrDuplicateID},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := ValidateJSON([]byte(tc.json), tc.opts)
			gotErr := map[ErrorCode]bool{}
			gotWarn := map[ErrorCode]bool{}
			for _, e := range report {
				if e.Severity == SevError {
					gotErr[e.Code] = true
				} else {
					gotWarn[e.Code] = true
				}
			}
			for _, code := range tc.want {
				if !gotErr[code] {
					t.Errorf("want hard error %s; report: %v", code, report)
				}
			}
			for _, code := range tc.wantWarn {
				if !gotWarn[code] {
					t.Errorf("want warning %s; report: %v", code, report)
				}
			}
			if len(tc.want) == 0 && len(tc.wantWarn) == 0 && len(report) != 0 {
				t.Errorf("want clean report, got %v", report)
			}
		})
	}
}

// TestUnreachableFixtureIsPrecise guards the one fixture assembled with a
// second replacement: the unreachable transition must come with a guard so
// only the intended codes appear.
func TestUnreachableFixtureIsPrecise(t *testing.T) {
	def := `{
      "schema": "weft.workflow.v1",
      "inputs": [{"name": "task", "type": "object", "required": true}],
      "places": [
        {"id": "task", "type": "object"},
        {"id": "result", "type": "object"},
        {"id": "x", "type": "string"}
      ],
      "transitions": [
        {"id": "run", "in": [{"place": "task"}], "out": [{"place": "result"}],
         "effect": {"kind": "tool", "tool": "search"}},
        {"id": "orphan", "in": [{"place": "x"}],
         "guard": {"op": "lit", "value": true},
         "out": [{"place": "x", "from": "x"}], "effect": {"kind": "noop"}}
      ]
    }`
	report := ValidateJSON([]byte(def), ValidateOpts{})
	hard := []ErrorCode{}
	for _, e := range report {
		if e.Severity == SevError {
			hard = append(hard, e.Code)
		}
	}
	if len(hard) != 2 || hard[0] != ErrUnreachable || hard[1] != ErrUnproducible {
		t.Errorf("want exactly [unreachable unproducible], got %v (%v)", hard, report)
	}
}

func replace(s, old, new string) string {
	if !strings.Contains(s, old) {
		panic("fixture replace: substring not found: " + old)
	}
	return strings.Replace(s, old, new, 1)
}

func withGuard(defJSON, guard string) string {
	return replace(defJSON, `"in": [{"place": "task"}], "out"`,
		fmt.Sprintf(`"in": [{"place": "task"}], "guard": %s, "out"`, guard))
}

// cycleDef builds a net with the unguarded cycle a -> inc1 -> b -> inc2 -> a
// plus a finish transition into a sink. budgetSnippet is injected verbatim
// before the transitions.
func cycleDef(budgetSnippet string) string {
	return `{
      "schema": "weft.workflow.v1",
      "inputs": [{"name": "a", "type": "number", "required": true}],
      "places": [
        {"id": "a", "type": "number"},
        {"id": "b", "type": "number"},
        {"id": "done", "type": "string"}
      ],
      ` + budgetSnippet + `
      "transitions": [
        {"id": "inc1", "in": [{"place": "a"}], "out": [{"place": "b", "value": 1}], "effect": {"kind": "noop"}},
        {"id": "inc2", "in": [{"place": "b"}], "out": [{"place": "a", "value": 2}], "effect": {"kind": "noop"}},
        {"id": "finish", "in": [{"place": "b"}], "out": [{"place": "done", "value": "x"}], "effect": {"kind": "noop"}}
      ]
    }`
}

func cycleDefGuarded(budgetSnippet string) string {
	out := replace(
		cycleDef(budgetSnippet),
		`{"id": "inc1", "in": [{"place": "a"}]`,
		`{"id": "inc1", "guard": {"op": "lit", "value": true}, "in": [{"place": "a"}]`,
	)
	// Every transition ON the cycle must be guarded for the warning case;
	// finish is not part of the cycle.
	return replace(out,
		`{"id": "inc2", "in": [{"place": "b"}]`,
		`{"id": "inc2", "guard": {"op": "lit", "value": true}, "in": [{"place": "b"}]`,
	)
}
