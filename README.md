<p align="center">
  <img src="assets/weft-logo.png" alt="Weft logo — a gopher weaving a colored Petri net" width="260">
</p>

# Weft

A deterministic workflow engine built on **bounded colored Petri nets**, in Go,
with a framework-agnostic browser visualizer in [`viz/`](viz/README.md).

Weft separates two layers:

1. **Definition** — a JSON schema (`weft.workflow.v1`) that an author (human or
   LLM) writes: typed *places*, colored *tokens* (`{type, value}`), and
   *transitions* with priorities, input/output arcs, optional guards, and
   effects (`tool | gate | subworkflow | noop`). Definitions are strictly
   validated and content-addressed by CID (`sha256-<hex>` over canonical
   JSON).
2. **Execution** — a deterministic, pure interpreter. A stepper/reducer:

   ```go
   outcome, err := weft.Step(ctx, run, def, effects)
   // StepOutcome: Fired | Parked | Done | Failed
   ```

   - Sequential deterministic firing, ordered by `(priority, transition id)`
     — the net describes parallelism, the kernel stays reproducible.
   - The **marking is the checkpoint**: small JSON you persist anywhere;
     resume = load the `Run`.
   - A `gate` effect **parks** the run for human approval; `Run.Approve`
     resumes it.
   - Every firing carries an idempotency key `(run_id, fence_epoch, firing_seq)`
     recorded before the effect runs.
   - Failed effects leave the marking untouched, so retries are clean.
   - Budgets (`max_firings`, `max_wall_seconds`, `max_tokens`) bound runaway
     cycles; the validator flags unguarded cycles that lack them.

## Petri-net visuals

Every definition can be rendered live in the browser with [`weft/viz`](viz/README.md):
places are circles (dashed = declared workflow input), transitions are rounded
rectangles with their effect/tool sublabel, green badges show token counts in a
place, and the last fired transition pulses yellow. Marking updates use the
same layout so runs animate cleanly from a checkpoint or a `workflow_step`
event.

| Purchase Approval (human gate) | Nightly Report (linear pipeline) |
|---|---|
| ![Purchase Approval Petri net](viz/screenshots/purchase-approval.png) | ![Nightly Report Petri net](viz/screenshots/nightly-report.png) |

![Batch Import token loop](viz/screenshots/batch-import.png)

These are screenshots of the step-through gallery in
[`viz/examples/`](viz/examples/) — all example workflows are generic and
kernel-validated.

## Getting started

### 1. Use the Go kernel

```bash
go get github.com/geekgonecrazy/weft
```

A complete runnable program is in [`examples/greet/main.go`](examples/greet/main.go):

```go
def, err := weft.ParseDefinition([]byte(defJSON))
if errs := weft.Validate(def, weft.ValidateOpts{}); weft.HasErrors(errs) {
    log.Fatal(errs)
}

run, err := weft.NewRun("demo", def, map[string]any{"name": "world"}, time.Now())
if err != nil {
    log.Fatal(err)
}
for {
    out, err := weft.Step(ctx, run, def, myEffects{})
    if err != nil {
        log.Fatal(err)
    }
    if out.Kind != weft.OutcomeFired {
        break
    }
}
fmt.Println(run.Marking.Counts()) // map[done:1]
```

`Effects` is the one interface a host implements:

```go
type Effects interface {
    Execute(ctx context.Context, step StepRequest) (StepResult, error)
}
```

Run it:

```bash
go run ./examples/greet
```

For authoring/approval previews, `weft.Simulate(def, inputs, 0)` dry-runs a
definition with stub effects and returns a firing trace plus required
tools/gates.

### 2. Render the net in the browser

`viz/` is a zero-dependency ESM module (also usable as the `weft-viz` package):

```html
<div id="net"></div>
<script type="module">
  import { mountPetriNet } from './viz/index.js'

  const viz = mountPetriNet(document.getElementById('net'), {
    definition: workflowDefinition, // weft.workflow.v1 JSON (object or text)
    marking: { request: 1 },        // {place: count}, {place: token[]}, or weft.Marking
    active: '',                     // transition id to highlight
  })

  // when the run advances:
  viz.update({ marking: { prepared: 1 }, active: 'prepare' })
</script>
```

Try the examples with no build step:

```bash
cd viz
python3 -m http.server 8765
# open http://localhost:8765/examples/
```

See [`viz/README.md`](viz/README.md) for the full API, theme variables, pure
layout helpers (`layoutPetri`, `normalizeMarking`), and examples.

## Self-contained by design

Weft imports **only the Go standard library**. Nothing about the outside
world leaks in:

- Tool/subworkflow execution goes through one interface:

  ```go
  type Effects interface {
      Execute(ctx context.Context, step StepRequest) (StepResult, error)
  }
  ```

- Known-tool checks and the wall clock are injected function types.
- Canonical JSON and CID computation live in the package.

No goroutines, no I/O, no concurrent marking mutation. Deterministic replay
falls out for free.

## LLM-friendly validation

The expected author is an LLM, so `Validate` assumes malice-by-incompetence
and returns **structured** findings — severity, stable code, JSON path — so an
agent loop can repair and resubmit. It checks schema shape, arc/token type
consistency, guard-AST well-formedness against available bindings,
reachability (Tarjan SCC for cycle analysis), sink existence, and budget
sanity.

`Simulate` dry-runs a definition with stub effects and auto-true gates,
producing a preview firing trace plus the required tool/gate/subworkflow
lists — useful for authoring previews and approval UIs.

## Client-side visualization (`viz/`)

`viz/` ships a framework-agnostic, zero-dependency ESM module for rendering
Weft definitions as colored Petri nets in the browser: deterministic layered
layout, an updatable SVG renderer (`mountPetriNet`), marking normalization,
and generic example workflows plus a step-through gallery. See
[`viz/README.md`](viz/README.md).

On the Go side, `Marking.Counts()` returns the compact `{place: count}` view a
renderer or SSE payload needs without exposing token payloads.

## Status

Core kernel, guard AST, validator, stepper, and simulation — implemented and
tested (schema, guards, validation, and kernel scenarios: sequence,
AND-split/join, conflict/choice, gate park/resume, budget-bounded retry loops,
determinism, checkpoint/resume reproducibility). The browser visualizer and
examples live in `viz/`.

Not yet built: persistence adapters (runs/firings in a store) and remote
effect execution — each host embeds Weft and wires `Effects` to its own
execution substrate.

## Tests

```bash
go test ./...          # kernel + example workflow validation
cd viz && node --test  # layout + marking helpers
```

## License

MIT — see [`LICENSE`](LICENSE).
