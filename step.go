package weft

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
)

// Effects executes the outside-facing part of an effect (workflow design doc:
// the kernel is pure; an executor around it supplies tools and subworkflows
// through this interface). Implementations MUST honor the idempotency key
// (RunID, FenceEpoch, FiringSeq) on StepRequest: if that key was already
// executed, return the original result instead of re-running the effect.
type Effects interface {
	Execute(ctx context.Context, req StepRequest) (StepResult, error)
}

// StepRequest is the recorded intent handed to Effects BEFORE the effect
// runs. Inputs are the transition's bound token values.
type StepRequest struct {
	RunID          string         `json:"run_id"`
	DefCID         string         `json:"def_cid,omitempty"`
	FenceEpoch     int64          `json:"fence_epoch"` // caller's lease/fence token
	FiringSeq      int64          `json:"firing_seq"`
	TransitionID   string         `json:"transition_id"`
	Kind           EffectKind     `json:"kind"`
	Tool           string         `json:"tool,omitempty"`
	SubworkflowCID string         `json:"subworkflow_cid,omitempty"`
	Inputs         map[string]any `json:"bound_inputs"`
}

// StepResult is what an effect produced. CID may be left empty; the kernel
// then computes it as the CID of the canonical encoding of Value.
type StepResult struct {
	Value any    `json:"value"`
	CID   string `json:"cid,omitempty"`
}

// OutcomeKind discriminates StepOutcome.
type OutcomeKind string

const (
	OutcomeFired  OutcomeKind = "fired"  // transition consumed and produced tokens
	OutcomeParked OutcomeKind = "parked" // gate awaiting approval; marking unchanged
	OutcomeDone   OutcomeKind = "done"   // quiescent: no enabled transition remains
	OutcomeFailed OutcomeKind = "failed" // effect failed or budget exhausted; marking unchanged
)

// StepOutcome reports what one Step did. Transition identifies the fired,
// parked, or failed transition; Reason carries the park/failure reason; Firing
// is the trace record (nil for Done and for budget failures, which record no
// firing attempt).
type StepOutcome struct {
	Kind       OutcomeKind `json:"kind"`
	Transition string      `json:"transition_id,omitempty"`
	Reason     string      `json:"reason,omitempty"`
	Firing     *Firing     `json:"firing,omitempty"`
}

// Step performs ONE deterministic firing on run driven by def.
//
// Selection: transitions whose input arcs can all bind tokens AND whose guard
// passes are enabled; the enabled transition with the lowest (priority,
// transition id) fires. Sequential by design — no goroutines, no concurrent
// marking mutation, so replay is reproducible.
//
// Effects: gate transitions Park with a reason naming the transition and gate
// until the caller records approval via Run.Approve (an approved gate fires as
// pure data movement). tool/subworkflow transitions call Effects.Execute,
// recording the firing intent before the call; a failed effect leaves the
// marking untouched so the caller can retry (Attempt increments per
// transition until a success resets nothing — attempts count all tries).
//
// Budgets (definition.Budget): max_firings bounds firing ATTEMPTS including
// failed and parked ones; max_wall_seconds is measured via the run's injected
// clock against Run.Start; max_tokens bounds tokens created (initial inputs
// included). Exhaustion is a Failed outcome, not a Go error.
//
// Errors (the Go error return) are kernel-level problems only: nil arguments,
// CID mismatch, nil Effects for an effectful transition.
func Step(ctx context.Context, run *Run, def *Definition, fx Effects) (StepOutcome, error) {
	switch {
	case run == nil:
		return StepOutcome{}, errors.New("workflow: nil run")
	case def == nil:
		return StepOutcome{}, errors.New("workflow: nil definition")
	}
	if err := def.VerifyCID(); err != nil {
		return StepOutcome{}, err
	}
	if run.DefCID != "" && def.CID != "" && run.DefCID != def.CID {
		return StepOutcome{}, fmt.Errorf("workflow: run %s was started against definition %s, given %s", run.ID, run.DefCID, def.CID)
	}
	if run.Marking.Tokens == nil {
		run.Marking.Tokens = map[string][]Token{}
	}

	cands := enabled(def, &run.Marking)
	if len(cands) == 0 {
		return StepOutcome{Kind: OutcomeDone}, nil
	}

	now := run.now()
	if b := def.Budget; b != nil {
		if b.MaxWallSeconds > 0 && now.Sub(run.Start) > time.Duration(b.MaxWallSeconds)*time.Second {
			return StepOutcome{Kind: OutcomeFailed, Reason: "budget: max_wall_seconds exceeded"}, nil
		}
		if b.MaxFirings > 0 && run.Seq >= int64(b.MaxFirings) {
			return StepOutcome{Kind: OutcomeFailed, Reason: "budget: max_firings exhausted"}, nil
		}
		if b.MaxTokens > 0 && run.TokensProduced >= b.MaxTokens {
			return StepOutcome{Kind: OutcomeFailed, Reason: "budget: max_tokens exhausted"}, nil
		}
	}

	sel := cands[0]
	run.Seq++
	if run.Attempts == nil {
		run.Attempts = map[string]int{}
	}
	run.Attempts[sel.t.ID]++
	fire := Firing{
		Seq:        run.Seq,
		Transition: sel.t.ID,
		Attempt:    run.Attempts[sel.t.ID],
		Inputs:     sel.bindings,
		Guard:      sel.guard,
		StartedAt:  now,
	}
	record := func() {
		fire.EndedAt = run.now()
		run.Firings = append(run.Firings, fire)
	}

	// Gates park until approved; approval turns them into data movement.
	if sel.t.Effect.Kind == EffectGate && !run.GateApprovals[sel.t.Effect.Gate] {
		fire.Error = fmt.Sprintf("parked: gate %q awaiting approval", sel.t.Effect.Gate)
		record()
		return StepOutcome{
			Kind:       OutcomeParked,
			Transition: sel.t.ID,
			Reason:     fire.Error,
			Firing:     &run.Firings[len(run.Firings)-1],
		}, nil
	}

	kind := sel.t.Effect.Kind
	var res StepResult
	if kind == EffectTool || kind == EffectSubworkflow {
		if fx == nil {
			return StepOutcome{}, fmt.Errorf("workflow: transition %q needs Effects, got nil", sel.t.ID)
		}
		req := StepRequest{
			RunID:          run.ID,
			DefCID:         def.CID,
			FenceEpoch:     run.FenceEpoch,
			FiringSeq:      run.Seq,
			TransitionID:   sel.t.ID,
			Kind:           kind,
			Tool:           sel.t.Effect.Tool,
			SubworkflowCID: sel.t.Effect.SubworkflowCID,
			Inputs:         cloneMap(sel.bindings),
		}
		r, err := fx.Execute(ctx, req)
		if err != nil {
			fire.Error = "effect failed: " + err.Error()
			record()
			return StepOutcome{Kind: OutcomeFailed, Transition: sel.t.ID, Reason: fire.Error, Firing: &run.Firings[len(run.Firings)-1]}, nil
		}
		res = r
	}

	// Build output tokens; only mutate the marking once everything checked.
	extra := map[string]any{"result": res.Value}
	toks, terr := produceOutputs(def, sel.t, sel.bindings, extra)
	if terr == nil && !run.lenient {
		terr = checkOutputTypes(def, sel.t, toks)
	}
	if terr != nil {
		fire.Error = terr.Error()
		record()
		return StepOutcome{Kind: OutcomeFailed, Transition: sel.t.ID, Reason: fire.Error, Firing: &run.Firings[len(run.Firings)-1]}, nil
	}

	consumeTokens(&run.Marking, sel.t, sel.tokIdx)
	for i, tok := range toks {
		run.Marking.Add(sel.t.Out[i].Place, tok)
	}
	run.TokensProduced += len(toks)

	if kind == EffectTool || kind == EffectSubworkflow {
		fire.ResultCID = res.CID
		if fire.ResultCID == "" {
			fire.ResultCID, _ = CanonicalCID(res.Value)
		}
	} else {
		fire.ResultCID, _ = CanonicalCID(toks)
	}
	fire.Produced = toks
	record()

	return StepOutcome{Kind: OutcomeFired, Transition: sel.t.ID, Firing: &run.Firings[len(run.Firings)-1]}, nil
}

// candidate is one enabled transition with a concrete binding of its input
// arcs to tokens in the current marking.
type candidate struct {
	t        *Transition
	bindings map[string]any
	tokIdx   map[int]int // input arc index -> token index in the place
	guard    *GuardResult
}

// enabled returns all enabled transitions ordered by (priority, id): each has
// a full, pattern-respecting token binding and a passing guard.
func enabled(def *Definition, m *Marking) []candidate {
	order := make([]*Transition, len(def.Transitions))
	for i := range def.Transitions {
		order[i] = &def.Transitions[i]
	}
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].Priority != order[j].Priority {
			return order[i].Priority < order[j].Priority
		}
		return order[i].ID < order[j].ID
	})
	var out []candidate
	for _, t := range order {
		idx, binds, ok := bindArcs(t, m)
		if !ok {
			continue
		}
		g := EvalGuard(t.Guard, binds)
		if !g.Passed {
			continue
		}
		out = append(out, candidate{t: t, bindings: binds, tokIdx: idx, guard: &g})
	}
	return out
}

// bindArcs finds, by deterministic backtracking in arc order (token order
// within a place), a distinct token for every input arc.
func bindArcs(t *Transition, m *Marking) (idx map[int]int, binds map[string]any, ok bool) {
	idx = map[int]int{}
	binds = map[string]any{}
	used := map[string]map[int]bool{}
	var rec func(i int) bool
	rec = func(i int) bool {
		if i == len(t.In) {
			return true
		}
		arc := t.In[i]
		label := arc.Binding()
		for j, tok := range m.Tokens[arc.Place] {
			if used[arc.Place][j] {
				continue
			}
			if arc.Pattern != nil {
				if res := EvalGuard(arc.Pattern, map[string]any{label: tok.Value}); !res.Passed {
					continue
				}
			}
			idx[i] = j
			binds[label] = tok.Value
			if used[arc.Place] == nil {
				used[arc.Place] = map[int]bool{}
			}
			used[arc.Place][j] = true
			if rec(i + 1) {
				return true
			}
			delete(idx, i)
			delete(binds, label)
			delete(used[arc.Place], j)
		}
		return false
	}
	if rec(0) {
		return idx, binds, true
	}
	return nil, nil, false
}

// produceOutputs materializes the transition's output tokens.
func produceOutputs(def *Definition, t *Transition, binds, extra map[string]any) ([]Token, error) {
	toks := make([]Token, 0, len(t.Out))
	for i := range t.Out {
		arc := &t.Out[i]
		pl := def.Place(arc.Place)
		if pl == nil {
			return nil, fmt.Errorf("output arc %d: unknown place %q", i, arc.Place)
		}
		var v any
		switch {
		case arc.From != "":
			src, ok := binds[arc.From]
			if !ok {
				src, ok = extra[arc.From]
			}
			if !ok {
				return nil, fmt.Errorf("output arc %d: no binding %q", i, arc.From)
			}
			v = src
			if arc.Path != "" {
				p, ok := getPath(v, arc.Path)
				if !ok {
					return nil, fmt.Errorf("output arc %d: path %s not found in binding %q", i, arc.Path, arc.From)
				}
				v = p
			}
		case arc.Value != nil:
			v = arc.Value
		case t.Effect.Kind == EffectTool || t.Effect.Kind == EffectSubworkflow:
			v = extra["result"]
		default:
			return nil, fmt.Errorf("output arc %d: needs from or value", i)
		}
		typ := pl.Type
		if arc.Type != "" {
			typ = arc.Type
		}
		if typ == TypeAny {
			typ = TypeOf(v)
		}
		toks = append(toks, Token{Type: typ, Value: v})
	}
	return toks, nil
}

// checkOutputTypes enforces color discipline of produced values against the
// destination places (skipped in simulate mode, where stub outputs are
// placeholders by definition).
func checkOutputTypes(def *Definition, t *Transition, toks []Token) error {
	for i, tok := range toks {
		pl := def.Place(t.Out[i].Place)
		if pl != nil && !ValueMatchesType(tok.Value, pl.Type) {
			return fmt.Errorf("output %d: value of type %s does not fit place %q (%s)", i, TypeOf(tok.Value), pl.ID, pl.Type)
		}
	}
	return nil
}

// consumeTokens removes the bound tokens from the marking (highest token index
// first per place so removals do not shift pending indexes).
func consumeTokens(m *Marking, t *Transition, idx map[int]int) {
	byPlace := map[string][]int{}
	for i, j := range idx {
		p := t.In[i].Place
		byPlace[p] = append(byPlace[p], j)
	}
	for p, js := range byPlace {
		sort.Sort(sort.Reverse(sort.IntSlice(js)))
		for _, j := range js {
			s := m.Tokens[p]
			m.Tokens[p] = append(s[:j], s[j+1:]...)
		}
	}
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
