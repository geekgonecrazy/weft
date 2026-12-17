package weft

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Severity distinguishes hard errors from advisory warnings in a validation
// report.
type Severity string

const (
	SevError   Severity = "error"
	SevWarning Severity = "warning"
)

// ErrorCode names one validator rule. The codes are stable identifiers so an
// agent repair loop can react to them programmatically.
type ErrorCode string

const (
	ErrParse          ErrorCode = "parse_error"      // JSON rejected (unknown field / syntax) — ValidateJSON only
	ErrSchema         ErrorCode = "schema_mismatch"  // schema field not exactly SchemaID
	ErrEmpty          ErrorCode = "empty_definition" // no places or no transitions
	ErrBadID          ErrorCode = "bad_id"           // id/label/identifier not machine-safe
	ErrDuplicateID    ErrorCode = "duplicate_id"     // place/transition id or arc label used twice
	ErrUnknownPlace   ErrorCode = "unknown_place"    // arc references a place that does not exist
	ErrArcNoInput     ErrorCode = "transition_without_inputs"
	ErrBadType        ErrorCode = "bad_type"           // type spelling is not a ValueType
	ErrTypeMismatch   ErrorCode = "type_mismatch"      // arc/input colors disagree
	ErrOutputArc      ErrorCode = "bad_output_arc"     // From/Path/Value misuse
	ErrGuard          ErrorCode = "bad_guard"          // guard AST structurally malformed
	ErrGuardBinding   ErrorCode = "guard_binding"      // guard references a binding that isn't there
	ErrInputPlace     ErrorCode = "bad_input"          // input has no place to deposit its token in
	ErrUnproducible   ErrorCode = "unproducible_place" // place with no producer and not an input place
	ErrUnreachable    ErrorCode = "unreachable_transition"
	ErrNoSink         ErrorCode = "no_sink"         // no reachable terminal place
	ErrUnboundedCycle ErrorCode = "unbounded_cycle" // error or warning, see Validate
	ErrBadBudget      ErrorCode = "bad_budget"      // budgets must be positive when set
	ErrEffect         ErrorCode = "bad_effect"      // effect kind payloads missing/overfull
	ErrUnknownTool    ErrorCode = "unknown_tool"    // injected KnownTools rejected the tool
)

// ValidationError is one structured finding: severity, stable code, a path
// into the definition (e.g. `transitions[2].guard.args[0]`), and a human
// detail for the repair loop.
type ValidationError struct {
	Severity Severity  `json:"severity"`
	Code     ErrorCode `json:"code"`
	Path     string    `json:"path"`
	Detail   string    `json:"detail"`
}

func (e ValidationError) Error() string {
	if e.Path == "" {
		return fmt.Sprintf("%s: %s: %s", e.Severity, e.Code, e.Detail)
	}
	return fmt.Sprintf("%s: %s at %s: %s", e.Severity, e.Code, e.Path, e.Detail)
}

// ValidateOpts carries the injected checks. KnownTools, when non-nil, is
// consulted for every tool effect; nil skips the known-tool check (the
// kernel itself never decides what tools exist).
type ValidateOpts struct {
	KnownTools func(name string) error
}

// HasErrors reports whether the report contains any hard errors (warnings
// alone are valid).
func HasErrors(report []ValidationError) bool {
	for _, e := range report {
		if e.Severity == SevError {
			return true
		}
	}
	return false
}

// ValidateErr validates and returns an error summarizing all hard errors, or
// nil. Useful at call sites that only care about pass/fail.
func ValidateErr(def *Definition, opts ValidateOpts) error {
	report := Validate(def, opts)
	var hard []string
	for _, e := range report {
		if e.Severity == SevError {
			hard = append(hard, e.Error())
		}
	}
	switch len(hard) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("workflow: invalid definition: %s", hard[0])
	default:
		return fmt.Errorf("workflow: invalid definition (%d errors): %s", len(hard), strings.Join(hard, "; "))
	}
}

// ValidateJSON parses strictly (unknown fields rejected) and validates.
func ValidateJSON(data []byte, opts ValidateOpts) []ValidationError {
	def, err := ParseDefinition(data)
	if err != nil {
		return []ValidationError{{
			Severity: SevError,
			Code:     ErrParse,
			Detail:   err.Error(),
		}}
	}
	return Validate(def, opts)
}

// Validate runs every rule and returns the full report (errors and warnings).
// An empty report means the definition is clean.
//
// Cycle policy (documented decision): a cycle whose transitions are all
// guarded still terminates only by guard luck, so ANY cycle without a
// max_firings budget is flagged — as an ERROR when the cycle contains an
// unguarded transition, as a WARNING when every transition on it is guarded.
var idRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

func Validate(def *Definition, opts ValidateOpts) []ValidationError {
	var errs []ValidationError
	add := func(sev Severity, code ErrorCode, path, format string, args ...any) {
		errs = append(errs, ValidationError{Severity: sev, Code: code, Path: path, Detail: fmt.Sprintf(format, args...)})
	}

	if def == nil {
		add(SevError, ErrSchema, "", "nil definition")
		return errs
	}

	// 1. Schema tag.
	if def.Schema != SchemaID {
		add(SevError, ErrSchema, "schema", "must be exactly %q, got %q", SchemaID, def.Schema)
	}

	// 2. Places: present, sane ids, sane types.
	if len(def.Places) == 0 {
		add(SevError, ErrEmpty, "places", "a workflow needs at least one place")
	}
	placeIDs := map[string]bool{}
	for i := range def.Places {
		p := &def.Places[i]
		path := fmt.Sprintf("places[%d]", i)
		if !idRe.MatchString(p.ID) {
			add(SevError, ErrBadID, path, "place id %q must match %s", p.ID, idRe.String())
		}
		if placeIDs[p.ID] {
			add(SevError, ErrDuplicateID, path, "place id %q used twice", p.ID)
		}
		placeIDs[p.ID] = true
		if !ValidType(string(p.Type)) {
			add(SevError, ErrBadType, path+".type", "unknown type %q", p.Type)
		}
	}

	// 3. Transitions: present, sane ids, at least one input arc.
	if len(def.Transitions) == 0 {
		add(SevError, ErrEmpty, "transitions", "a workflow needs at least one transition")
	}
	transIDs := map[string]bool{}
	for i := range def.Transitions {
		t := &def.Transitions[i]
		path := fmt.Sprintf("transitions[%d]", i)
		if !idRe.MatchString(t.ID) {
			add(SevError, ErrBadID, path+".id", "transition id %q must match %s", t.ID, idRe.String())
		}
		if transIDs[t.ID] {
			add(SevError, ErrDuplicateID, path+".id", "transition id %q used twice", t.ID)
		}
		transIDs[t.ID] = true
		if len(t.In) == 0 {
			add(SevError, ErrArcNoInput, path+".in", "every transition needs at least one input arc (otherwise it is always enabled)")
		}
	}

	// 4. Inputs: names, types, and a place to land in.
	inputNames := map[string]bool{}
	for i := range def.Inputs {
		in := &def.Inputs[i]
		path := fmt.Sprintf("inputs[%d]", i)
		if !idRe.MatchString(in.Name) {
			add(SevError, ErrBadID, path+".name", "input name %q must match %s", in.Name, idRe.String())
		}
		if inputNames[in.Name] {
			add(SevError, ErrDuplicateID, path+".name", "input name %q used twice", in.Name)
		}
		inputNames[in.Name] = true
		if !ValidType(string(in.Type)) {
			add(SevError, ErrBadType, path+".type", "unknown type %q", in.Type)
			continue
		}
		pl := def.Place(in.Name)
		if pl == nil {
			add(SevError, ErrInputPlace, path, "input %q has no place of the same name to receive its token", in.Name)
			continue
		}
		if in.Type != TypeAny && pl.Type != TypeAny && in.Type != pl.Type {
			add(SevError, ErrTypeMismatch, path+".type",
				"input %q is %s but place %q is %s", in.Name, in.Type, pl.ID, pl.Type)
		}
	}

	// 5. Arcs, guards, effects per transition.
	for i := range def.Transitions {
		t := &def.Transitions[i]
		path := fmt.Sprintf("transitions[%d]", i)

		// 5a. Input arcs: resolve, unique bindings, sane patterns.
		bindings := map[string]ValueType{}
		for j := range t.In {
			a := &t.In[j]
			apath := fmt.Sprintf("%s.in[%d]", path, j)
			if def.Place(a.Place) == nil {
				add(SevError, ErrUnknownPlace, apath+".place", "no place %q", a.Place)
				continue
			}
			label := a.Binding()
			if !idRe.MatchString(label) {
				add(SevError, ErrBadID, apath+".label", "label %q must match %s", label, idRe.String())
			}
			if _, dup := bindings[label]; dup {
				add(SevError, ErrDuplicateID, apath, "binding label %q already used by this transition", label)
			}
			bindings[label] = def.Place(a.Place).Type
			if a.Pattern != nil {
				checkGuard(a.Pattern, bindings, apath+".pattern", &errs)
			}
		}

		// 5b. Output arcs: resolve, color match, value discipline.
		for j := range t.Out {
			a := &t.Out[j]
			apath := fmt.Sprintf("%s.out[%d]", path, j)
			pl := def.Place(a.Place)
			if pl == nil {
				add(SevError, ErrUnknownPlace, apath+".place", "no place %q", a.Place)
			}
			if a.Type != "" {
				if !ValidType(string(a.Type)) {
					add(SevError, ErrBadType, apath+".type", "unknown type %q", a.Type)
				} else if pl != nil && a.Type != TypeAny && pl.Type != TypeAny && a.Type != pl.Type {
					add(SevError, ErrTypeMismatch, apath+".type",
						"arc produces %s but place %q is %s", a.Type, pl.ID, pl.Type)
				}
			}
			hasFrom := a.From != ""
			hasValue := a.Value != nil
			if hasFrom {
				if _, ok := bindings[a.From]; !ok {
					add(SevError, ErrOutputArc, apath+".from", "no input binding %q on this transition", a.From)
				}
				if hasValue {
					add(SevError, ErrOutputArc, apath, "cannot set both from and value")
				}
			}
			if a.Path != "" && !hasFrom {
				add(SevError, ErrOutputArc, apath+".path", "path requires from")
			}
			if !hasFrom && !hasValue && (t.Effect.Kind == EffectNoop || t.Effect.Kind == EffectGate) {
				add(SevError, ErrOutputArc, apath,
					"%s effects move data: the arc needs from or value", t.Effect.Kind)
			}
		}

		// 5c. Guard.
		if t.Guard != nil {
			checkGuard(t.Guard, bindings, path+".guard", &errs)
		}

		// 5d. Effect payload discipline.
		epath := path + ".effect"
		switch t.Effect.Kind {
		case EffectTool:
			if t.Effect.Tool == "" {
				add(SevError, ErrEffect, epath+".tool", "tool effect needs a tool name (the capability requirement lives on the transition)")
			}
		case EffectGate:
			if t.Effect.Gate == "" {
				add(SevError, ErrEffect, epath+".gate", "gate effect needs a gate identifier")
			}
		case EffectSubworkflow:
			if t.Effect.SubworkflowCID == "" {
				add(SevError, ErrEffect, epath+".subworkflow_cid", "subworkflow effect needs a workflow CID")
			}
		case EffectNoop:
			// nothing to check
		default:
			add(SevError, ErrEffect, epath+".kind", "unknown effect kind %q", t.Effect.Kind)
		}
		if t.Effect.Kind == EffectTool && t.Effect.Tool != "" && opts.KnownTools != nil {
			if err := opts.KnownTools(t.Effect.Tool); err != nil {
				add(SevError, ErrUnknownTool, epath+".tool", "tool %q: %v", t.Effect.Tool, err)
			}
		}
	}

	// 6. Reachability: seed with input places, close over transitions whose
	// input arcs are all available.
	avail := map[string]bool{}
	for _, in := range def.Inputs {
		if placeIDs[in.Name] {
			avail[in.Name] = true
		}
	}
	reachable := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for i := range def.Transitions {
			t := &def.Transitions[i]
			if reachable[t.ID] || len(t.In) == 0 {
				continue
			}
			ok := true
			for _, a := range t.In {
				if !avail[a.Place] {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			reachable[t.ID] = true
			changed = true
			for _, a := range t.Out {
				if !avail[a.Place] {
					avail[a.Place] = true
					changed = true
				}
			}
		}
	}
	for i := range def.Transitions {
		if !reachable[def.Transitions[i].ID] {
			add(SevError, ErrUnreachable, fmt.Sprintf("transitions[%d]", i),
				"transition %q is not reachable from the initial marking", def.Transitions[i].ID)
		}
	}
	for i := range def.Places {
		if !avail[def.Places[i].ID] {
			add(SevError, ErrUnproducible, fmt.Sprintf("places[%d]", i),
				"place %q has no producer and is not an input place — no token can ever sit there", def.Places[i].ID)
		}
	}

	// 7. At least one reachable sink: a place no transition consumes from.
	consumed := map[string]bool{}
	for i := range def.Transitions {
		for _, a := range def.Transitions[i].In {
			consumed[a.Place] = true
		}
	}
	sink := false
	for i := range def.Places {
		if avail[def.Places[i].ID] && !consumed[def.Places[i].ID] {
			sink = true
			break
		}
	}
	if !sink {
		add(SevError, ErrNoSink, "places", "no reachable sink place (a place with no outgoing arcs) — the workflow could never terminate")
	}

	// 8. Cycles vs budget (policy in the Validate doc comment).
	budgeted := def.Budget != nil && def.Budget.MaxFirings > 0
	if !budgeted {
		for _, scc := range cycles(def) {
			var trans []string
			unguarded := false
			for _, node := range scc {
				if !strings.HasPrefix(node, "t:") {
					continue
				}
				id := strings.TrimPrefix(node, "t:")
				trans = append(trans, id)
				if tr := def.Transition(id); tr != nil && tr.Guard == nil {
					unguarded = true
				}
			}
			if len(trans) == 0 {
				continue
			}
			sort.Strings(trans)
			cyclePath := "cycle:" + strings.Join(trans, ",")
			if unguarded {
				add(SevError, ErrUnboundedCycle, cyclePath,
					"cycle %v has unguarded transitions and no budget.max_firings — it could fire forever", trans)
			} else {
				add(SevWarning, ErrUnboundedCycle, cyclePath,
					"guarded cycle %v has no budget.max_firings — termination rests entirely on the guards", trans)
			}
		}
	}

	// 9. Budget sanity: zero/unset means unbounded, set means positive.
	if def.Budget != nil {
		b := def.Budget
		if b.MaxFirings < 0 {
			add(SevError, ErrBadBudget, "budget.max_firings", "must be positive when set, got %d", b.MaxFirings)
		}
		if b.MaxWallSeconds < 0 {
			add(SevError, ErrBadBudget, "budget.max_wall_seconds", "must be positive when set, got %d", b.MaxWallSeconds)
		}
		if b.MaxTokens < 0 {
			add(SevError, ErrBadBudget, "budget.max_tokens", "must be positive when set, got %d", b.MaxTokens)
		}
	}

	return errs
}

// checkGuard statically walks a guard AST: structural well-formedness, then
// binding references and single-segment type assertions against the
// transition's bindings (label → place color).
func checkGuard(e *GuardExpr, bindings map[string]ValueType, path string, errs *[]ValidationError) {
	add := func(code ErrorCode, sub, format string, args ...any) {
		*errs = append(*errs, ValidationError{
			Severity: SevError,
			Code:     code,
			Path:     path + sub,
			Detail:   fmt.Sprintf(format, args...),
		})
	}
	if e == nil {
		add(ErrGuard, "", "missing guard expression")
		return
	}
	switch e.Op {
	case GuardLit:
		if e.Value == nil {
			add(ErrGuard, ".value", "lit node needs a non-null value")
		}
		if e.Path != "" || e.As != "" || len(e.Args) != 0 {
			add(ErrGuard, "", "lit node takes only value")
		}
		return

	case GuardGet:
		if e.Path == "" {
			add(ErrGuard, ".path", "get node needs a path")
			return
		}
		if e.As != "" && !ValidType(e.As) {
			add(ErrGuard, ".as", "unknown type assertion %q", e.As)
		}
		if len(e.Args) != 0 {
			add(ErrGuard, "", "get node takes no args")
			return
		}
		seg := strings.SplitN(e.Path, ".", 2)[0]
		bt, ok := bindings[seg]
		if !ok {
			add(ErrGuardBinding, ".path", "no binding %q on this transition (have %v)", seg, labels(bindings))
			return
		}
		if e.As != "" && !strings.Contains(e.Path, ".") && e.As != string(TypeAny) && bt != TypeAny && bt != ValueType(e.As) {
			add(ErrTypeMismatch, ".as", "binding %q is %s, asserted %s", seg, bt, e.As)
		}
		return

	case GuardAnd, GuardOr:
		if len(e.Args) == 0 {
			add(ErrGuard, ".args", "%s needs at least one argument", e.Op)
			return
		}
		checkBoolChildren(e, bindings, path, errs)
		return

	case GuardNot:
		if len(e.Args) != 1 {
			add(ErrGuard, ".args", "not needs exactly one argument, got %d", len(e.Args))
			return
		}
		checkBoolChildren(e, bindings, path, errs)
		return

	case GuardEq, GuardNeq, GuardLt, GuardLte, GuardGt, GuardGte:
		if len(e.Args) != 2 {
			add(ErrGuard, ".args", "%s needs exactly two arguments, got %d", e.Op, len(e.Args))
			return
		}
		for i, a := range e.Args {
			if a == nil || (a.Op != GuardGet && a.Op != GuardLit) {
				add(ErrGuard, fmt.Sprintf(".args[%d]", i), "%s arguments must be get or lit nodes", e.Op)
				continue
			}
			checkGuard(a, bindings, fmt.Sprintf("%s.args[%d]", path, i), errs)
		}
		return

	case GuardExists:
		if len(e.Args) != 1 {
			add(ErrGuard, ".args", "exists needs exactly one argument, got %d", len(e.Args))
			return
		}
		if a := e.Args[0]; a == nil || a.Op != GuardGet {
			add(ErrGuard, ".args[0]", "exists takes a get node")
		} else {
			checkGuard(a, bindings, path+".args[0]", errs)
		}
		return

	case GuardIn:
		if len(e.Args) != 2 {
			add(ErrGuard, ".args", "in needs exactly two arguments, got %d", len(e.Args))
			return
		}
		for i, a := range e.Args {
			if a == nil || (a.Op != GuardGet && a.Op != GuardLit) {
				add(ErrGuard, fmt.Sprintf(".args[%d]", i), "in arguments must be get or lit nodes")
				continue
			}
			checkGuard(a, bindings, fmt.Sprintf("%s.args[%d]", path, i), errs)
		}
		if a := e.Args[1]; a != nil && a.Op == GuardLit {
			if _, ok := a.Value.([]any); !ok {
				add(ErrGuard, ".args[1].value", "in allowlist must be an array literal")
			}
		}
		return

	default:
		add(ErrGuard, ".op", "unknown op %q", e.Op)
	}
}

// checkBoolChildren validates the children of a logical node: they must be
// logical or comparison nodes, not bare getters/literals.
func checkBoolChildren(e *GuardExpr, bindings map[string]ValueType, path string, errs *[]ValidationError) {
	for i, a := range e.Args {
		if a == nil {
			*errs = append(*errs, ValidationError{Severity: SevError, Code: ErrGuard, Path: fmt.Sprintf("%s.args[%d]", path, i), Detail: "nil argument"})
			continue
		}
		switch a.Op {
		case GuardAnd, GuardOr, GuardNot, GuardEq, GuardNeq, GuardLt, GuardLte, GuardGt, GuardGte, GuardExists, GuardIn:
			checkGuard(a, bindings, fmt.Sprintf("%s.args[%d]", path, i), errs)
		default:
			*errs = append(*errs, ValidationError{
				Severity: SevError,
				Code:     ErrGuard,
				Path:     fmt.Sprintf("%s.args[%d]", path, i),
				Detail:   fmt.Sprintf("%s arguments must be boolean-producing ops, not %q", e.Op, a.Op),
			})
		}
	}
}

func labels(m map[string]ValueType) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// cycles returns the node sets (places as "p:<id>", transitions as "t:<id>")
// of every nontrivial strongly-connected component — i.e. every cycle — of
// the bipartite net graph.
func cycles(def *Definition) [][]string {
	adj := map[string][]string{}
	nodes := map[string]bool{}
	for i := range def.Places {
		nodes["p:"+def.Places[i].ID] = true
	}
	for i := range def.Transitions {
		id := "t:" + def.Transitions[i].ID
		nodes[id] = true
		for _, a := range def.Transitions[i].In {
			adj["p:"+a.Place] = append(adj["p:"+a.Place], id)
		}
		for _, a := range def.Transitions[i].Out {
			adj[id] = append(adj[id], "p:"+a.Place)
		}
	}

	index := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var sccs [][]string
	counter := 0

	var strong func(v string)
	strong = func(v string) {
		index[v] = counter
		low[v] = counter
		counter++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range adj[v] {
			if !nodes[w] {
				continue
			}
			if _, seen := index[w]; !seen {
				strong(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if onStack[w] {
				if index[w] < low[v] {
					low[v] = index[w]
				}
			}
		}
		if low[v] == index[v] {
			var scc []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				scc = append(scc, w)
				if w == v {
					break
				}
			}
			if len(scc) > 1 {
				sccs = append(sccs, scc)
			} else {
				for _, w := range adj[v] { // self-loop
					if w == v {
						sccs = append(sccs, scc)
						break
					}
				}
			}
		}
	}
	for n := range nodes {
		if _, seen := index[n]; !seen {
			strong(n)
		}
	}
	// Deterministic order for stable reports.
	out := make([][]string, 0, len(sccs))
	for _, scc := range sccs {
		sort.Strings(scc)
		out = append(out, scc)
	}
	sort.Slice(out, func(i, j int) bool { return strings.Join(out[i], ",") < strings.Join(out[j], ",") })
	return out
}
