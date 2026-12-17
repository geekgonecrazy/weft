package weft

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

var baseTime = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func mustDef(t *testing.T, s string) *Definition {
	t.Helper()
	def, err := ParseDefinition([]byte(s))
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	return def
}

func mustRun(t *testing.T, def *Definition, inputs map[string]any) *Run {
	t.Helper()
	run, err := NewRun("r1", def, inputs, baseTime)
	if err != nil {
		t.Fatalf("NewRun: %v", err)
	}
	run.Clock = fixedClock(baseTime)
	return run
}

// stepOK runs Step and fails the test on kernel-level errors.
func stepOK(t *testing.T, run *Run, def *Definition, fx Effects) StepOutcome {
	t.Helper()
	out, err := Step(context.Background(), run, def, fx)
	if err != nil {
		t.Fatalf("Step: unexpected kernel error: %v", err)
	}
	return out
}

// recEffects records every StepRequest (to assert idempotency keys) and
// delegates to fn when set.
type recEffects struct {
	reqs []StepRequest
	fn   func(req StepRequest) (StepResult, error)
}

func (r *recEffects) Execute(_ context.Context, req StepRequest) (StepResult, error) {
	r.reqs = append(r.reqs, req)
	if r.fn != nil {
		return r.fn(req)
	}
	return StepResult{Value: map[string]any{"ok": true}}, nil
}

const seqDef = `{
  "schema": "weft.workflow.v1",
  "name": "seq",
  "inputs": [{"name": "start", "type": "string", "required": true}],
  "places": [
    {"id": "start", "type": "string"},
    {"id": "mid", "type": "string"},
    {"id": "end", "type": "string"}
  ],
  "transitions": [
    {"id": "a", "in": [{"place": "start"}], "out": [{"place": "mid", "from": "start"}], "effect": {"kind": "noop"}},
    {"id": "b", "in": [{"place": "mid"}], "out": [{"place": "end", "from": "mid"}], "effect": {"kind": "noop"}}
  ],
  "budget": {"max_firings": 10}
}`

const andJoinDef = `{
  "schema": "weft.workflow.v1",
  "name": "and-join",
  "inputs": [{"name": "go", "type": "string", "required": true}],
  "places": [
    {"id": "go", "type": "string"},
    {"id": "left", "type": "string"},
    {"id": "right", "type": "string"},
    {"id": "joined", "type": "string"}
  ],
  "transitions": [
    {"id": "split", "in": [{"place": "go"}],
     "out": [{"place": "left", "from": "go"}, {"place": "right", "from": "go"}],
     "effect": {"kind": "noop"}},
    {"id": "join", "in": [{"place": "left", "label": "l"}, {"place": "right", "label": "r"}],
     "out": [{"place": "joined", "from": "l"}],
     "effect": {"kind": "noop"}}
  ],
  "budget": {"max_firings": 10}
}`

const choiceDef = `{
  "schema": "weft.workflow.v1",
  "name": "conflict",
  "inputs": [{"name": "p", "type": "string", "required": true}],
  "places": [
    {"id": "p", "type": "string"},
    {"id": "hi", "type": "string"},
    {"id": "lo", "type": "string"}
  ],
  "transitions": [
    {"id": "takes_hi", "priority": 1, "in": [{"place": "p"}], "out": [{"place": "hi", "from": "p"}], "effect": {"kind": "noop"}},
    {"id": "takes_lo", "priority": 2, "in": [{"place": "p"}], "out": [{"place": "lo", "from": "p"}], "effect": {"kind": "noop"}}
  ],
  "budget": {"max_firings": 10}
}`

const guardChoiceDef = `{
  "schema": "weft.workflow.v1",
  "name": "guard-choice",
  "inputs": [{"name": "doc", "type": "object", "required": true}],
  "places": [
    {"id": "doc", "type": "object"},
    {"id": "big", "type": "object"},
    {"id": "small", "type": "object"}
  ],
  "transitions": [
    {"id": "big", "in": [{"place": "doc", "label": "d"}],
     "guard": {"op": "gt", "args": [{"op": "get", "path": "d.size", "as": "number"}, {"op": "lit", "value": 10}]},
     "out": [{"place": "big", "from": "d"}], "effect": {"kind": "noop"}},
    {"id": "small", "in": [{"place": "doc", "label": "d"}],
     "guard": {"op": "lte", "args": [{"op": "get", "path": "d.size", "as": "number"}, {"op": "lit", "value": 10}]},
     "out": [{"place": "small", "from": "d"}], "effect": {"kind": "noop"}}
  ],
  "budget": {"max_firings": 10}
}`

const gateDef = `{
  "schema": "weft.workflow.v1",
  "name": "gate",
  "inputs": [{"name": "req", "type": "string", "required": true}],
  "places": [
    {"id": "req", "type": "string"},
    {"id": "approved", "type": "string"}
  ],
  "transitions": [
    {"id": "approve", "in": [{"place": "req", "label": "r"}],
     "out": [{"place": "approved", "from": "r"}],
     "effect": {"kind": "gate", "gate": "manager"}}
  ],
  "budget": {"max_firings": 10}
}`

const toolDef = `{
  "schema": "weft.workflow.v1",
  "name": "tool",
  "inputs": [{"name": "task", "type": "object", "required": true}],
  "places": [
    {"id": "task", "type": "object"},
    {"id": "result", "type": "object"}
  ],
  "transitions": [
    {"id": "run", "in": [{"place": "task", "label": "t"}],
     "out": [{"place": "result"}],
     "effect": {"kind": "tool", "tool": "search"}}
  ],
  "budget": {"max_firings": 10}
}`

const retryDef = `{
  "schema": "weft.workflow.v1",
  "name": "retry",
  "inputs": [{"name": "job", "type": "object", "required": true}],
  "places": [
    {"id": "job", "type": "object"},
    {"id": "dead", "type": "object"}
  ],
  "transitions": [
    {"id": "work", "in": [{"place": "job", "label": "j"}],
     "out": [{"place": "job", "value": {"n": 1}}],
     "effect": {"kind": "tool", "tool": "flaky"}},
    {"id": "abandon", "priority": 9, "in": [{"place": "job"}],
     "out": [{"place": "dead", "from": "job"}],
     "effect": {"kind": "noop"}}
  ],
  "budget": {"max_firings": 3}
}`

func TestAllKernelFixturesValidateClean(t *testing.T) {
	for name, def := range map[string]*Definition{
		"seq":          mustDef(t, seqDef),
		"and_join":     mustDef(t, andJoinDef),
		"choice":       mustDef(t, choiceDef),
		"guard_choice": mustDef(t, guardChoiceDef),
		"gate":         mustDef(t, gateDef),
		"tool":         mustDef(t, toolDef),
		"retry":        mustDef(t, retryDef),
	} {
		if report := Validate(def, ValidateOpts{}); HasErrors(report) {
			t.Errorf("%s: fixture should validate clean, got %v", name, report)
		}
	}
}

func TestSequenceFiresToDone(t *testing.T) {
	def := mustDef(t, seqDef)
	run := mustRun(t, def, map[string]any{"start": "go"})

	if out := stepOK(t, run, def, nil); out.Kind != OutcomeFired || out.Transition != "a" {
		t.Fatalf("step 1: want fired a, got %+v", out)
	}
	if run.Marking.Count("mid") != 1 || run.Marking.Count("start") != 0 {
		t.Fatalf("step 1: marking wrong: %+v", run.Marking)
	}
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeFired || out.Transition != "b" {
		t.Fatalf("step 2: want fired b, got %+v", out)
	}
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeDone {
		t.Fatalf("step 3: want done, got %+v", out)
	}
	if run.TokensProduced != 3 {
		t.Errorf("tokens produced: want 3, got %d", run.TokensProduced)
	}
	if len(run.Firings) != 2 || run.Firings[0].Seq != 1 || run.Firings[1].Seq != 2 {
		t.Errorf("firings: %+v", run.Firings)
	}
	if run.Attempts["a"] != 1 || run.Attempts["b"] != 1 {
		t.Errorf("attempts: %+v", run.Attempts)
	}
	// Done is stable: stepping a finished run keeps returning Done.
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeDone {
		t.Errorf("step after done: want done, got %+v", out)
	}
}

func TestANDSplitJoin(t *testing.T) {
	def := mustDef(t, andJoinDef)
	run := mustRun(t, def, map[string]any{"go": "x"})

	if out := stepOK(t, run, def, nil); out.Kind != OutcomeFired || out.Transition != "split" {
		t.Fatalf("step 1: want split, got %+v", out)
	}
	if run.Marking.Count("left") != 1 || run.Marking.Count("right") != 1 {
		t.Fatalf("split should produce one token per branch: %+v", run.Marking)
	}
	// The join is not enabled until BOTH branches hold a token; with only
	// this marking the next step is the join itself.
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeFired || out.Transition != "join" {
		t.Fatalf("step 2: want join, got %+v", out)
	}
	if run.Marking.Count("joined") != 1 || run.Marking.Count("left") != 0 || run.Marking.Count("right") != 0 {
		t.Fatalf("join should consume both branches: %+v", run.Marking)
	}
	if got := run.Marking.Tokens["joined"][0].Value; got != "x" {
		t.Errorf("joined token: want x, got %v", got)
	}
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeDone {
		t.Errorf("want done, got %+v", out)
	}
}

func TestConflictResolvedByPriority(t *testing.T) {
	def := mustDef(t, choiceDef)
	run := mustRun(t, def, map[string]any{"p": "tok"})

	if out := stepOK(t, run, def, nil); out.Kind != OutcomeFired || out.Transition != "takes_hi" {
		t.Fatalf("want takes_hi (lower priority number first), got %+v", out)
	}
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeDone {
		t.Fatalf("want done, got %+v", out)
	}
	for _, f := range run.Firings {
		if f.Transition == "takes_lo" {
			t.Errorf("starved transition fired: %+v", f)
		}
	}
}

func TestGuardChoice(t *testing.T) {
	def := mustDef(t, guardChoiceDef)

	run := mustRun(t, def, map[string]any{"doc": map[string]any{"size": json.Number("42")}})
	out := stepOK(t, run, def, nil)
	if out.Kind != OutcomeFired || out.Transition != "big" {
		t.Fatalf("doc.size=42: want big, got %+v", out)
	}
	if out.Firing == nil || out.Firing.Guard == nil || !out.Firing.Guard.Passed {
		t.Errorf("firing should record a passing guard result: %+v", out.Firing)
	}

	run2 := mustRun(t, def, map[string]any{"doc": map[string]any{"size": json.Number("3")}})
	if out := stepOK(t, run2, def, nil); out.Kind != OutcomeFired || out.Transition != "small" {
		t.Fatalf("doc.size=3: want small, got %+v", out)
	}
}

func TestGateParksUntilApproved(t *testing.T) {
	def := mustDef(t, gateDef)
	run := mustRun(t, def, map[string]any{"req": "r-1"})

	out := stepOK(t, run, def, nil)
	if out.Kind != OutcomeParked || out.Transition != "approve" {
		t.Fatalf("want parked approve, got %+v", out)
	}
	if !strings.Contains(out.Reason, "manager") {
		t.Errorf("park reason should identify the gate: %q", out.Reason)
	}
	if run.Marking.Count("req") != 1 || run.Marking.Count("approved") != 0 {
		t.Fatalf("parking must not touch the marking: %+v", run.Marking)
	}
	if run.Seq != 1 || len(run.Firings) != 1 || !strings.HasPrefix(run.Firings[0].Error, "parked:") {
		t.Fatalf("park should be recorded in the trace: seq=%d firings=%+v", run.Seq, run.Firings)
	}

	// Still parked on retry; attempt counter advances.
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeParked || run.Attempts["approve"] != 2 {
		t.Fatalf("want parked again with attempt 2, got %+v attempts=%v", out, run.Attempts)
	}

	run.Approve("manager")
	out = stepOK(t, run, def, nil)
	if out.Kind != OutcomeFired || out.Transition != "approve" {
		t.Fatalf("after approval want fired, got %+v", out)
	}
	if run.Marking.Count("approved") != 1 || run.Marking.Tokens["approved"][0].Value != "r-1" {
		t.Fatalf("approved token wrong: %+v", run.Marking)
	}
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeDone {
		t.Errorf("want done, got %+v", out)
	}
}

func TestToolEffectRecordsIntentAndResult(t *testing.T) {
	def := mustDef(t, toolDef)
	fx := &recEffects{fn: func(req StepRequest) (StepResult, error) {
		return StepResult{Value: map[string]any{"hits": json.Number("3")}}, nil
	}}
	run := mustRun(t, def, map[string]any{"task": map[string]any{"q": "robots"}})
	run.FenceEpoch = 7

	out := stepOK(t, run, def, fx)
	if out.Kind != OutcomeFired || out.Transition != "run" {
		t.Fatalf("want fired run, got %+v", out)
	}
	if len(fx.reqs) != 1 {
		t.Fatalf("want exactly one Execute call, got %d", len(fx.reqs))
	}
	req := fx.reqs[0]
	if req.RunID != "r1" || req.FenceEpoch != 7 || req.FiringSeq != 1 ||
		req.TransitionID != "run" || req.Kind != EffectTool || req.Tool != "search" {
		t.Errorf("idempotent intent record wrong: %+v", req)
	}
	if got := req.Inputs["t"]; got == nil {
		t.Errorf("request should carry bound inputs: %+v", req.Inputs)
	}

	tok := run.Marking.Tokens["result"][0]
	if got, ok := tok.Value.(map[string]any); !ok || got["hits"] != json.Number("3") {
		t.Errorf("result token wrong: %+v", tok)
	}
	wantCID, err := CanonicalCID(tok.Value)
	if err != nil {
		t.Fatal(err)
	}
	if out.Firing.ResultCID != wantCID {
		t.Errorf("result cid: want %s, got %s", wantCID, out.Firing.ResultCID)
	}
	if out.Firing.ResultCID != "" && !strings.HasPrefix(out.Firing.ResultCID, "sha256-") {
		t.Errorf("cid format: %s", out.Firing.ResultCID)
	}
}

func TestEffectFailureLeavesMarkingAndRetries(t *testing.T) {
	def := mustDef(t, toolDef)
	boom := errors.New("boom")
	fx := &recEffects{fn: func(req StepRequest) (StepResult, error) {
		return StepResult{}, boom
	}}
	run := mustRun(t, def, map[string]any{"task": map[string]any{"q": "x"}})

	for i := 1; i <= 2; i++ {
		out := stepOK(t, run, def, fx)
		if out.Kind != OutcomeFailed {
			t.Fatalf("attempt %d: want failed, got %+v", i, out)
		}
		if !strings.Contains(out.Reason, "boom") {
			t.Errorf("attempt %d: reason should carry the effect error: %q", i, out.Reason)
		}
		if run.Marking.Count("task") != 1 || run.Marking.Count("result") != 0 {
			t.Fatalf("failed effect must not mutate the marking: %+v", run.Marking)
		}
		if run.Attempts["run"] != i {
			t.Errorf("attempt counter: want %d, got %d", i, run.Attempts["run"])
		}
	}
	// Each retry is a NEW intent with its own firing seq (idempotency key).
	if len(fx.reqs) != 2 || fx.reqs[0].FiringSeq == fx.reqs[1].FiringSeq {
		t.Errorf("retries must get distinct firing seqs: %+v", fx.reqs)
	}
}

func TestOutputTypeMismatchFailsWithoutMutating(t *testing.T) {
	def := mustDef(t, toolDef)
	def.Places[1].Type = TypeString // result place now string; tool returns object
	fx := &recEffects{fn: func(req StepRequest) (StepResult, error) {
		return StepResult{Value: map[string]any{"nope": true}}, nil
	}}
	run := mustRun(t, def, map[string]any{"task": map[string]any{"q": "x"}})

	out := stepOK(t, run, def, fx)
	if out.Kind != OutcomeFailed || !strings.Contains(out.Reason, "does not fit place") {
		t.Fatalf("want failed with type error, got %+v", out)
	}
	if run.Marking.Count("result") != 0 || run.Marking.Count("task") != 1 {
		t.Errorf("marking must be untouched: %+v", run.Marking)
	}
}

func TestRetryLoopBoundedByBudget(t *testing.T) {
	def := mustDef(t, retryDef)
	fx := &recEffects{fn: func(req StepRequest) (StepResult, error) {
		return StepResult{}, errors.New("still flaky")
	}}
	run := mustRun(t, def, map[string]any{"job": map[string]any{"n": json.Number("0")}})

	var attempts []int
	for i := 0; i < 3; i++ {
		out := stepOK(t, run, def, fx)
		if out.Kind != OutcomeFailed {
			t.Fatalf("step %d: want failed, got %+v", i+1, out)
		}
		attempts = append(attempts, run.Attempts["work"])
	}
	if len(attempts) != 3 || attempts[0] != 1 || attempts[2] != 3 {
		t.Errorf("attempts should be 1,2,3: %v", attempts)
	}
	out := stepOK(t, run, def, fx)
	if out.Kind != OutcomeFailed || out.Reason != "budget: max_firings exhausted" {
		t.Fatalf("want budget exhaustion, got %+v", out)
	}
	if run.Seq != 3 || len(run.Firings) != 3 {
		t.Errorf("budget failure must not record a new firing: seq=%d firings=%d", run.Seq, len(run.Firings))
	}
}

func TestWallClockBudget(t *testing.T) {
	def := mustDef(t, seqDef)
	def.Budget.MaxWallSeconds = 10
	run := mustRun(t, def, map[string]any{"start": "go"})
	run.Clock = fixedClock(baseTime.Add(11 * time.Second))

	out := stepOK(t, run, def, nil)
	if out.Kind != OutcomeFailed || out.Reason != "budget: max_wall_seconds exceeded" {
		t.Fatalf("want wall budget failure, got %+v", out)
	}
	if len(run.Firings) != 0 {
		t.Errorf("no firing should be recorded: %+v", run.Firings)
	}
}

func TestTokenBudget(t *testing.T) {
	def := mustDef(t, seqDef)
	def.Budget.MaxTokens = 2
	run := mustRun(t, def, map[string]any{"start": "go"})

	if out := stepOK(t, run, def, nil); out.Kind != OutcomeFired {
		t.Fatalf("first step should fire (2 tokens produced total), got %+v", out)
	}
	out := stepOK(t, run, def, nil)
	if out.Kind != OutcomeFailed || out.Reason != "budget: max_tokens exhausted" {
		t.Fatalf("want token budget exhaustion, got %+v", out)
	}
}

func TestDeterminismSameInputsSameOrder(t *testing.T) {
	fx := func() *recEffects {
		return &recEffects{fn: func(req StepRequest) (StepResult, error) {
			return StepResult{Value: map[string]any{"v": json.Number("1")}}, nil
		}}
	}
	for name, d := range map[string]string{"seq": seqDef, "and_join": andJoinDef} {
		def := mustDef(t, d)
		runA := mustRun(t, def, map[string]any{initialInput(t, def): "x"})
		runB := mustRun(t, def, map[string]any{initialInput(t, def): "x"})
		fxA, fxB := fx(), fx()
		for i := 0; i < 4; i++ {
			if out := stepOK(t, runA, def, fxA); out.Kind == OutcomeDone {
				break
			}
			if out := stepOK(t, runB, def, fxB); out.Kind == OutcomeDone {
				break
			}
		}
		a, err := json.Marshal(runA.Firings)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(runB.Firings)
		if err != nil {
			t.Fatal(err)
		}
		if string(a) != string(b) {
			t.Errorf("%s: firing order diverged:\n%s\n%s", name, a, b)
		}
		ma, _ := json.Marshal(runA.Marking)
		mb, _ := json.Marshal(runB.Marking)
		if string(ma) != string(mb) {
			t.Errorf("%s: markings diverged:\n%s\n%s", name, ma, mb)
		}
	}
}

func initialInput(t *testing.T, def *Definition) string {
	t.Helper()
	if len(def.Inputs) == 0 {
		t.Fatal("fixture has no inputs")
	}
	return def.Inputs[0].Name
}

func TestCheckpointResumeReproducesRun(t *testing.T) {
	def := mustDef(t, seqDef)
	inputs := map[string]any{"start": "go"}

	// Uninterrupted run.
	full := mustRun(t, def, inputs)
	stepOK(t, full, def, nil)
	stepOK(t, full, def, nil)

	// Checkpointed run: one step, serialize, reload, finish.
	part := mustRun(t, def, inputs)
	stepOK(t, part, def, nil)
	blob, err := RunJSON(part)
	if err != nil {
		t.Fatal(err)
	}
	var resumed Run
	if err := json.Unmarshal(blob, &resumed); err != nil {
		t.Fatal(err)
	}
	resumed.Clock = fixedClock(baseTime)
	stepOK(t, &resumed, def, nil)

	a, _ := json.Marshal(full.Firings)
	b, _ := json.Marshal(resumed.Firings)
	if string(a) != string(b) {
		t.Errorf("resumed trace differs:\n%s\n%s", a, b)
	}
	ma, _ := json.Marshal(full.Marking)
	mb, _ := json.Marshal(resumed.Marking)
	if string(ma) != string(mb) {
		t.Errorf("resumed marking differs:\n%s\n%s", ma, mb)
	}
}

func TestNewRunInputValidation(t *testing.T) {
	def := mustDef(t, seqDef)

	if _, err := NewRun("r", def, map[string]any{}, baseTime); err == nil || !strings.Contains(err.Error(), "missing required input") {
		t.Errorf("want missing-required error, got %v", err)
	}
	if _, err := NewRun("r", def, map[string]any{"start": "s", "ghost": 1}, baseTime); err == nil || !strings.Contains(err.Error(), "unknown input") {
		t.Errorf("want unknown-input error, got %v", err)
	}
	if _, err := NewRun("r", def, map[string]any{"start": 42}, baseTime); err == nil || !strings.Contains(err.Error(), "declared string") {
		t.Errorf("want type error, got %v", err)
	}

	// Optional inputs may be absent; an empty marking then finishes instantly.
	def.Inputs[0].Required = false
	run, err := NewRun("r", def, map[string]any{}, baseTime)
	if err != nil {
		t.Fatalf("optional input absent: %v", err)
	}
	if out := stepOK(t, run, def, nil); out.Kind != OutcomeDone {
		t.Errorf("empty marking should be done, got %+v", out)
	}
}

func TestDefinitionCIDAndVerify(t *testing.T) {
	def := mustDef(t, seqDef)
	if err := def.VerifyCID(); err != nil {
		t.Fatalf("empty cid should verify trivially: %v", err)
	}

	cid, err := DefinitionCID(def)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cid, "sha256-") || len(cid) != len("sha256-")+64 {
		t.Fatalf("cid format: %s", cid)
	}
	// CID is stable across recomputation and ignores the cid field itself.
	cid2, _ := DefinitionCID(def)
	if cid != cid2 {
		t.Errorf("cid not deterministic: %s vs %s", cid, cid2)
	}
	def.CID = cid
	if err := def.VerifyCID(); err != nil {
		t.Fatalf("correct cid should verify: %v", err)
	}

	def.CID = "sha256-" + strings.Repeat("0", 64)
	if err := def.VerifyCID(); err == nil {
		t.Error("tampered cid should fail verification")
	}
}
