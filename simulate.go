package weft

import (
	"context"
	"errors"
	"sort"
	"time"
)

// SimStep is one entry of a simulation preview trace.
type SimStep struct {
	Seq        int64          `json:"seq"`
	Transition string         `json:"transition_id"`
	Effect     EffectKind     `json:"effect"`
	Inputs     map[string]any `json:"bound_inputs,omitempty"`
	Guard      *GuardResult   `json:"guard_result,omitempty"`
	Produced   []Token        `json:"produced,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// SimResult is the dry-run preview the authoring UI shows before anything is
// executed for real.
type SimResult struct {
	Done         bool      `json:"done"`             // reached quiescence
	Exhausted    bool      `json:"exhausted"`        // hit maxSteps with transitions still enabled
	Failed       bool      `json:"failed,omitempty"` // a step failed under stub effects
	FailReason   string    `json:"fail_reason,omitempty"`
	Steps        int       `json:"steps"`
	Trace        []SimStep `json:"trace"`
	FinalMarking Marking   `json:"final_marking"`
	// Required capabilities if the workflow ran for real:
	RequiredTools []string `json:"required_tools,omitempty"`
	Gates         []string `json:"gates,omitempty"`
	Subworkflows  []string `json:"subworkflows,omitempty"`
}

// Simulate dry-runs def from the given inputs: noop effects fire for real
// (they are pure data movement), tool/subworkflow effects get deterministic
// stub results, and gates are auto-approved. Output-token type checks are
// skipped because stub outputs are placeholders by definition. Use it to
// preview the firing sequence and the capability list before execution.
func Simulate(def *Definition, inputs map[string]any, maxSteps int) (*SimResult, error) {
	if def == nil {
		return nil, errors.New("workflow: nil definition")
	}
	if maxSteps <= 0 {
		maxSteps = 1000
	}
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	run, err := NewRun("simulate", def, inputs, start)
	if err != nil {
		return nil, err
	}
	// Frozen clock: wall budgets never trip in a preview; timestamps in the
	// trace are constant and therefore diff-stable.
	run.Clock = func() time.Time { return start }
	run.lenient = true
	run.GateApprovals = map[string]bool{}
	for i := range def.Transitions {
		if t := &def.Transitions[i]; t.Effect.Kind == EffectGate && t.Effect.Gate != "" {
			run.GateApprovals[t.Effect.Gate] = true
		}
	}

	res := &SimResult{Trace: []SimStep{}}
	for i := 0; i < maxSteps; i++ {
		out, err := Step(context.Background(), run, def, simEffects{})
		if err != nil {
			return nil, err
		}
		if out.Kind == OutcomeDone {
			res.Done = true
			break
		}
		res.Steps = i + 1
		if out.Kind == OutcomeFailed {
			res.Failed = true
			res.FailReason = out.Reason
			break
		}
		// Fired (parks cannot happen: every gate is approved up front).
	}
	res.Exhausted = !res.Done && !res.Failed
	res.FinalMarking = run.Marking
	for _, f := range run.Firings {
		step := SimStep{
			Seq:        f.Seq,
			Transition: f.Transition,
			Inputs:     f.Inputs,
			Guard:      f.Guard,
			Produced:   f.Produced,
			Error:      f.Error,
		}
		if t := def.Transition(f.Transition); t != nil {
			step.Effect = t.Effect.Kind
		}
		res.Trace = append(res.Trace, step)
	}
	res.RequiredTools, res.Gates, res.Subworkflows = effectLists(def)
	return res, nil
}

// simEffects is the stub effect executor: deterministic placeholder values,
// never an error.
type simEffects struct{}

func (simEffects) Execute(_ context.Context, req StepRequest) (StepResult, error) {
	switch req.Kind {
	case EffectTool:
		return StepResult{Value: map[string]any{"simulated": true, "tool": req.Tool}}, nil
	case EffectSubworkflow:
		return StepResult{Value: map[string]any{"simulated": true, "subworkflow": req.SubworkflowCID}}, nil
	}
	return StepResult{}, nil
}

// effectLists collects the sorted, unique capability requirements of a
// definition.
func effectLists(def *Definition) (tools, gates, subs []string) {
	tset := map[string]bool{}
	gset := map[string]bool{}
	sset := map[string]bool{}
	for i := range def.Transitions {
		e := def.Transitions[i].Effect
		switch e.Kind {
		case EffectTool:
			if e.Tool != "" {
				tset[e.Tool] = true
			}
		case EffectGate:
			if e.Gate != "" {
				gset[e.Gate] = true
			}
		case EffectSubworkflow:
			if e.SubworkflowCID != "" {
				sset[e.SubworkflowCID] = true
			}
		}
	}
	tools = keys(tset)
	gates = keys(gset)
	subs = keys(sset)
	return tools, gates, subs
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
