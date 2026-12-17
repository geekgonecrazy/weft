package weft

import (
	"encoding/json"
	"testing"
)

const simDef = `{
  "schema": "weft.workflow.v1",
  "name": "sim",
  "inputs": [{"name": "task", "type": "object", "required": true}],
  "places": [
    {"id": "task", "type": "object"},
    {"id": "raw", "type": "object"},
    {"id": "approved", "type": "object"},
    {"id": "done", "type": "object"}
  ],
  "transitions": [
    {"id": "fetch", "in": [{"place": "task"}], "out": [{"place": "raw"}],
     "effect": {"kind": "tool", "tool": "search"}},
    {"id": "signoff", "priority": 1, "in": [{"place": "raw", "label": "r"}],
     "out": [{"place": "approved", "from": "r"}],
     "effect": {"kind": "gate", "gate": "manager"}},
    {"id": "ship", "in": [{"place": "approved", "label": "a"}],
     "out": [{"place": "done", "from": "a"}],
     "effect": {"kind": "subworkflow", "subworkflow_cid": "sha256-abc"}}
  ],
  "budget": {"max_firings": 10}
}`

func TestSimulatePreview(t *testing.T) {
	def := mustDef(t, simDef)
	res, err := Simulate(def, map[string]any{"task": map[string]any{"q": "x"}}, 0)
	if err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	if !res.Done {
		t.Errorf("want done, got %+v", res)
	}
	if res.Steps != 3 {
		t.Errorf("want 3 steps, got %d", res.Steps)
	}
	wantOrder := []string{"fetch", "signoff", "ship"}
	for i, id := range wantOrder {
		if res.Trace[i].Transition != id {
			t.Errorf("trace[%d]: want %s, got %s", i, id, res.Trace[i].Transition)
		}
	}
	if len(res.RequiredTools) != 1 || res.RequiredTools[0] != "search" {
		t.Errorf("required tools: %v", res.RequiredTools)
	}
	if len(res.Gates) != 1 || res.Gates[0] != "manager" {
		t.Errorf("gates: %v", res.Gates)
	}
	if len(res.Subworkflows) != 1 || res.Subworkflows[0] != "sha256-abc" {
		t.Errorf("subworkflows: %v", res.Subworkflows)
	}
	// Gate fired (auto-approved) and data flowed end to end via stub outputs:
	// the fetch stub value is copied through signoff into done.
	if res.FinalMarking.Count("done") != 1 {
		t.Errorf("done place should hold the stub token: %+v", res.FinalMarking)
	}
	tok := res.FinalMarking.Tokens["done"][0]
	val, _ := tok.Value.(map[string]any)
	if val["simulated"] != true || val["tool"] != "search" {
		t.Errorf("stub value wrong: %+v", tok)
	}
}

func TestSimulateExhaustion(t *testing.T) {
	def := mustDef(t, seqDef)
	res, err := Simulate(def, map[string]any{"start": "go"}, 1)
	if err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	if res.Done || !res.Exhausted || res.Steps != 1 {
		t.Errorf("want exhausted after 1 step, got %+v", res)
	}
	if len(res.Trace) != 1 || res.Trace[0].Transition != "a" {
		t.Errorf("trace: %+v", res.Trace)
	}
}

func TestSimulateIsDeterministic(t *testing.T) {
	def := mustDef(t, simDef)
	inputs := map[string]any{"task": map[string]any{"q": "x"}}
	a, err := Simulate(def, inputs, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Simulate(def, inputs, 0)
	if err != nil {
		t.Fatal(err)
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("simulate diverged:\n%s\n%s", ja, jb)
	}
}

func TestSimulateRejectsBadInput(t *testing.T) {
	def := mustDef(t, simDef)
	if _, err := Simulate(def, map[string]any{}, 0); err == nil {
		t.Error("missing required input should fail")
	}
	if _, err := Simulate(nil, map[string]any{}, 0); err == nil {
		t.Error("nil definition should fail")
	}
}
