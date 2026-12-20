package weft

import (
	"encoding/json"
	"fmt"
	"time"
)

// Token is one colored token: a typed JSON value sitting in a place. Large
// payloads are referenced by CID string by convention; the kernel never
// inspects value contents except through guards and output transforms.
type Token struct {
	Type  ValueType `json:"type"`
	Value any       `json:"value"`
}

// Marking is the multiset of tokens per place. It IS the checkpoint: persist
// the JSON encoding of a Run (or of a bare Marking) and reload it to resume.
// Map keys marshal sorted and token slices keep insertion order, so the
// encoding is deterministic.
type Marking struct {
	Tokens map[string][]Token `json:"tokens"`
}

// Add appends a token to a place.
func (m *Marking) Add(place string, tok Token) {
	if m.Tokens == nil {
		m.Tokens = map[string][]Token{}
	}
	m.Tokens[place] = append(m.Tokens[place], tok)
}

// Count returns the number of tokens currently in a place.
func (m *Marking) Count(place string) int { return len(m.Tokens[place]) }

// Counts returns the non-empty places of the marking as a place -> token-count
// map. It is the compact, token-value-free view a host can publish or render
// without exposing payloads.
func (m Marking) Counts() map[string]int {
	out := map[string]int{}
	for place, toks := range m.Tokens {
		if len(toks) > 0 {
			out[place] = len(toks)
		}
	}
	return out
}

// Firing is one trace record: the kernel records the intent BEFORE any
// outside effect runs (Inputs + StartedAt), and the outcome afterwards
// (ResultCID, Error, EndedAt). (The run's id, fence epoch, and Seq together
// form the idempotency key an executor deduplicates on — see StepRequest.)
type Firing struct {
	Seq        int64          `json:"seq"`
	Transition string         `json:"transition_id"`
	Attempt    int            `json:"attempt"`
	Inputs     map[string]any `json:"bound_inputs,omitempty"`
	Guard      *GuardResult   `json:"guard_result,omitempty"`
	Error      string         `json:"error,omitempty"` // failure or park reason
	StartedAt  time.Time      `json:"started_at"`
	EndedAt    time.Time      `json:"ended_at"`
	ResultCID  string         `json:"result_cid,omitempty"`
	Produced   []Token        `json:"produced,omitempty"`
}

// Run is the full, serializable state of one workflow execution: marking,
// firing sequence counter, budgets consumed, trace, and gate approvals. Given
// the same definition and the same injected effects/approvals, the firing
// sequence is reproducible from a reloaded Run.
type Run struct {
	ID             string          `json:"id"`
	DefCID         string          `json:"def_cid,omitempty"`
	FenceEpoch     int64           `json:"fence_epoch"`
	Seq            int64           `json:"seq"` // last assigned firing sequence number
	Start          time.Time       `json:"start"`
	TokensProduced int             `json:"tokens_produced"`
	Marking        Marking         `json:"marking"`
	Firings        []Firing        `json:"firings,omitempty"`
	GateApprovals  map[string]bool `json:"gate_approvals,omitempty"` // gate id -> approved
	Attempts       map[string]int  `json:"attempts,omitempty"`       // transition id -> attempt counter
	// Clock is injected, not serialized (nil means time.Now). Set it to a
	// controlled function to make wall-clock budgets and trace timestamps
	// deterministic in tests and replay.
	Clock func() time.Time `json:"-"`

	lenient bool // simulate mode: skip output-token type checks
}

// now returns the injected time, or the real clock.
func (r *Run) now() time.Time {
	if r.Clock != nil {
		return r.Clock()
	}
	return time.Now()
}

// NewRun builds a run in its initial marking: each provided input is type
// checked against its declaration and deposited as one token into the place
// of the same name. Inputs not declared on the definition are rejected, and
// required inputs must be present — assume the caller is also an LLM.
func NewRun(id string, def *Definition, inputs map[string]any, now time.Time) (*Run, error) {
	if def == nil {
		return nil, fmt.Errorf("workflow: nil definition")
	}
	if err := def.VerifyCID(); err != nil {
		return nil, err
	}
	r := &Run{
		ID:      id,
		DefCID:  def.CID,
		Start:   now,
		Marking: Marking{Tokens: map[string][]Token{}},
	}
	for _, in := range def.Inputs {
		pl := def.Place(in.Name)
		if pl == nil {
			return nil, fmt.Errorf("workflow: input %q has no place of the same name", in.Name)
		}
		v, ok := inputs[in.Name]
		if !ok {
			if in.Required {
				return nil, fmt.Errorf("workflow: missing required input %q", in.Name)
			}
			continue
		}
		if !ValueMatchesType(v, in.Type) {
			return nil, fmt.Errorf("workflow: input %q holds %s, declared %s", in.Name, TypeOf(v), in.Type)
		}
		if !ValueMatchesType(v, pl.Type) {
			return nil, fmt.Errorf("workflow: input %q holds %s but place %q is %s", in.Name, TypeOf(v), pl.ID, pl.Type)
		}
		typ := in.Type
		if typ == TypeAny {
			typ = TypeOf(v)
		}
		r.Marking.Add(in.Name, Token{Type: typ, Value: v})
		r.TokensProduced++
	}
	for name := range inputs {
		if def.Input(name) == nil {
			return nil, fmt.Errorf("workflow: unknown input %q (definition declares %v)", name, inputNames(def))
		}
	}
	return r, nil
}

// Approve marks a gate approved so its transition can fire on a later Step.
func (r *Run) Approve(gate string) {
	if r.GateApprovals == nil {
		r.GateApprovals = map[string]bool{}
	}
	r.GateApprovals[gate] = true
}

func inputNames(def *Definition) []string {
	out := make([]string, 0, len(def.Inputs))
	for _, in := range def.Inputs {
		out = append(out, in.Name)
	}
	return out
}

// RunJSON is a convenience for checkpointing: the canonical-ish (encoding/json
// sorted-map) serialization of the run state. Resume = json.Unmarshal back
// into a Run (re-inject Clock afterwards).
func RunJSON(r *Run) ([]byte, error) { return json.Marshal(r) }
