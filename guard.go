package weft

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Guard op names. The guard language is a restricted typed predicate AST —
// deliberately NOT free-form strings, NOT CEL/expr (deferred, workflow design
// doc). LLM tooling generates these trees directly; the validator walks them
// and the evaluator is total.
const (
	GuardAnd = "and"
	GuardOr  = "or"
	GuardNot = "not"
	GuardEq  = "eq"
	GuardNeq = "neq"
	GuardLt  = "lt"
	GuardLte = "lte"
	GuardGt  = "gt"
	GuardGte = "gte"
	GuardIn  = "in" // allowlist membership

	GuardExists = "exists" // path resolves (and type assertion holds)
	GuardGet    = "get"    // typed getter: dot path into a bound token value
	GuardLit    = "lit"    // literal value
)

// GuardExpr is one node of the guard AST. A single struct keeps the JSON
// shape LLM tooling must emit small and uniform:
//
//   - op: one of the Guard* constants (required);
//   - get nodes: Path is a dot path whose first segment is an input-arc
//     binding label; As is an optional type assertion (a ValueType spelling);
//   - lit nodes: Value is the literal (must be non-null);
//   - and/or/not/eq/neq/lt/lte/gt/gte/exists/in: Args are sub-expressions.
//
// Type discipline: comparison arguments must be get or lit nodes; and/or/not
// arguments must be logical/comparison nodes; `in` takes (value, array).
type GuardExpr struct {
	Op    string       `json:"op"`
	Path  string       `json:"path,omitempty"`
	As    string       `json:"as,omitempty"`
	Value any          `json:"value,omitempty"`
	Args  []*GuardExpr `json:"args,omitempty"`
}

// GuardResult is the outcome of evaluating a guard. The evaluator is total:
// any type error or missing path yields Passed=false with a Reason — never an
// error return, never a panic. A nil guard counts as passed.
type GuardResult struct {
	Passed bool   `json:"passed"`
	Reason string `json:"reason,omitempty"`
}

// EvalGuard evaluates expr against the transition's bindings (label → token
// value). Total: see GuardResult.
func EvalGuard(expr *GuardExpr, bindings map[string]any) GuardResult {
	if expr == nil {
		return GuardResult{Passed: true}
	}
	v, reason := evalExpr(expr, bindings)
	if reason != "" {
		return GuardResult{Passed: false, Reason: reason}
	}
	bv, ok := v.(bool)
	if !ok {
		return GuardResult{Passed: false, Reason: "guard does not evaluate to a boolean"}
	}
	if bv {
		return GuardResult{Passed: true}
	}
	return GuardResult{Passed: false, Reason: "guard evaluated false"}
}

// evalExpr returns either a value or a non-empty error reason.
func evalExpr(e *GuardExpr, b map[string]any) (any, string) {
	if e == nil {
		return nil, "nil expression node"
	}
	switch e.Op {
	case GuardLit:
		if e.Value == nil {
			return nil, "lit node without a value"
		}
		return e.Value, ""

	case GuardGet:
		if e.Path == "" {
			return nil, "get node without a path"
		}
		v, ok := getPath(b, e.Path)
		if !ok {
			return nil, "path not found: " + e.Path
		}
		if e.As != "" && e.As != string(TypeAny) {
			if !ValueMatchesType(v, ValueType(e.As)) {
				return nil, fmt.Sprintf("path %s holds %s, asserted %s", e.Path, TypeOf(v), e.As)
			}
		}
		return v, ""

	case GuardExists:
		if len(e.Args) != 1 {
			return nil, "exists requires exactly one argument"
		}
		if _, reason := evalExpr(e.Args[0], b); reason != "" {
			return false, ""
		}
		return true, ""

	case GuardAnd, GuardOr:
		if len(e.Args) == 0 {
			return nil, e.Op + " requires at least one argument"
		}
		vals := make([]bool, len(e.Args))
		for i, a := range e.Args {
			v, reason := evalExpr(a, b)
			if reason != "" {
				return nil, reason
			}
			bv, ok := v.(bool)
			if !ok {
				return nil, fmt.Sprintf("%s argument %d is not a boolean", e.Op, i)
			}
			vals[i] = bv
		}
		if e.Op == GuardAnd {
			for _, v := range vals {
				if !v {
					return false, ""
				}
			}
			return true, ""
		}
		for _, v := range vals {
			if v {
				return true, ""
			}
		}
		return false, ""

	case GuardNot:
		if len(e.Args) != 1 {
			return nil, "not requires exactly one argument"
		}
		v, reason := evalExpr(e.Args[0], b)
		if reason != "" {
			return nil, reason // errors propagate; total result stays false
		}
		bv, ok := v.(bool)
		if !ok {
			return nil, "not argument is not a boolean"
		}
		return !bv, ""

	case GuardEq, GuardNeq, GuardLt, GuardLte, GuardGt, GuardGte:
		if len(e.Args) != 2 {
			return nil, e.Op + " requires exactly two arguments"
		}
		l, reason := evalExpr(e.Args[0], b)
		if reason != "" {
			return nil, reason
		}
		r, reason := evalExpr(e.Args[1], b)
		if reason != "" {
			return nil, reason
		}
		return compareVals(e.Op, l, r)

	case GuardIn:
		if len(e.Args) != 2 {
			return nil, "in requires exactly two arguments"
		}
		v, reason := evalExpr(e.Args[0], b)
		if reason != "" {
			return nil, reason
		}
		set, reason := evalExpr(e.Args[1], b)
		if reason != "" {
			return nil, reason
		}
		arr, ok := set.([]any)
		if !ok {
			return nil, "in requires an array as its second argument"
		}
		// Loose membership: elements of a different type simply aren't
		// members (compareVals type errors are ignored here on purpose).
		for _, el := range arr {
			if eq, _ := compareVals(GuardEq, v, el); eq {
				return true, ""
			}
		}
		return false, ""

	default:
		return nil, "unknown op " + strconv.Quote(e.Op)
	}
}

// compareVals applies a comparison with coherent-type discipline: comparing
// values of different JSON types is a type error (reason), which callers turn
// into guard-false. lt/lte/gt/gte work on numbers and on strings.
func compareVals(op string, l, r any) (bool, string) {
	ln, lok := asNum(l)
	rn, rok := asNum(r)
	switch op {
	case GuardEq, GuardNeq:
		var eq bool
		switch {
		case lok && rok:
			eq = ln == rn
		case isStr(l) && isStr(r):
			eq = l.(string) == r.(string)
		case isBool(l) && isBool(r):
			eq = l.(bool) == r.(bool)
		case l == nil && r == nil:
			eq = true
		default:
			return false, fmt.Sprintf("type mismatch: %s vs %s", TypeOf(l), TypeOf(r))
		}
		if op == GuardEq {
			return eq, ""
		}
		return !eq, ""
	case GuardLt, GuardLte, GuardGt, GuardGte:
		var c int
		switch {
		case lok && rok:
			switch {
			case ln < rn:
				c = -1
			case ln > rn:
				c = 1
			}
		case isStr(l) && isStr(r):
			c = strings.Compare(l.(string), r.(string))
		default:
			return false, fmt.Sprintf("type mismatch: %s vs %s", TypeOf(l), TypeOf(r))
		}
		switch op {
		case GuardLt:
			return c < 0, ""
		case GuardLte:
			return c <= 0, ""
		case GuardGt:
			return c > 0, ""
		default:
			return c >= 0, ""
		}
	}
	return false, "unknown comparison " + op
}

func isStr(v any) bool  { _, ok := v.(string); return ok }
func isBool(v any) bool { _, ok := v.(bool); return ok }

// asNum coerces the JSON number spellings the kernel may hold.
func asNum(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// getPath navigates a dot path: map keys by name, array elements by numeric
// index. The first segment resolves against the bindings map itself (an
// input-arc binding label).
//
// A string-valued node carrying JSON (tool results arrive as JSON text) is
// decoded on demand before descending, so a path can address into structured
// outputs without changing their token color (e.g. "result.ids" on compose's
// JSON report, or "results.messages.0.id" on an MCP response).
func getPath(v any, path string) (any, bool) {
	if path == "" {
		return nil, false
	}
	cur := v
	for _, seg := range strings.Split(path, ".") {
		if s, ok := cur.(string); ok {
			var dec any
			if err := json.Unmarshal([]byte(s), &dec); err != nil {
				return nil, false
			}
			cur = dec
		}
		switch node := cur.(type) {
		case map[string]any:
			nxt, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = nxt
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}
