// Run a minimal Weft workflow with a custom Effects implementation:
//
//	go run ./examples/greet
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/geekgonecrazy/weft"
)

// effects is the host side of a tool transition. Here it just returns a value;
// a real host would call an API / MCP tool / LLM and return its result.
type effects struct{}

func (effects) Execute(ctx context.Context, req weft.StepRequest) (weft.StepResult, error) {
	name, _ := req.Inputs["name"].(string)
	return weft.StepResult{Value: "hello, " + name}, nil
}

func main() {
	const defJSON = `{
		"schema": "weft.workflow.v1",
		"name": "greet",
		"inputs": [
			{"name": "name", "type": "string", "required": true}
		],
		"places": [
			{"id": "name", "type": "string"},
			{"id": "done", "type": "any"}
		],
		"transitions": [
			{
				"id": "greet",
				"in": [{"place": "name"}],
				"out": [{"place": "done"}],
				"effect": {"kind": "tool", "tool": "greet"}
			}
		],
		"budget": {"max_firings": 5}
	}`

	def, err := weft.ParseDefinition([]byte(defJSON))
	if err != nil {
		panic(err)
	}
	if errs := weft.Validate(def, weft.ValidateOpts{}); weft.HasErrors(errs) {
		panic(fmt.Sprint(errs))
	}

	run, err := weft.NewRun("demo", def, map[string]any{"name": "world"}, time.Now())
	if err != nil {
		panic(err)
	}

	for {
		out, err := weft.Step(context.Background(), run, def, effects{})
		if err != nil {
			panic(err)
		}
		fmt.Printf("step: %s %s\n", out.Kind, out.Transition)
		if out.Kind != weft.OutcomeFired {
			break
		}
	}
	fmt.Printf("done place holds %d token(s)\n", run.Marking.Count("done"))
}
