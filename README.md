# Weft

A deterministic workflow engine built on **bounded colored Petri nets**, in Go.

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

## Status

Core kernel, guard AST, validator, stepper, and simulation — implemented and
tested (98 cases across schema, guards, validation, and kernel scenarios:
sequence, AND-split/join, conflict/choice, gate park/resume, budget-bounded
retry loops, determinism, checkpoint/resume reproducibility).

Not yet built: persistence adapters (runs/firings in a store) and remote
effect execution — each host embeds Weft and wires `Effects` to its own
execution substrate.

## Client-side visualization (`viz/`)

`viz/` ships a framework-agnostic, zero-dependency ESM module for rendering
Weft definitions as colored Petri nets in the browser: deterministic layered
layout, an updatable SVG renderer (`mountPetriNet`), marking normalization,
and generic example workflows plus a step-through gallery. See
[`viz/README.md`](viz/README.md).

On the Go side, `Marking.Counts()` returns the compact `{place: count}` view a
renderer or SSE payload needs without exposing token payloads.

## Tests

```bash
go test ./...
```
