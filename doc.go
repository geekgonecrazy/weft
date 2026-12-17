// Package weft implements a deterministic workflow engine built on bounded
// colored Petri nets: authored workflow definitions, validated into immutable
// CID-addressed form, plus a deterministic, pure stepping interpreter over
// markings.
//
// Weft is deliberately self-contained: it imports only the Go standard
// library. Everything the kernel needs from the outside world —
// tool/subworkflow execution, known-tool checks, the wall clock — is injected
// via interfaces or function types defined here. It carries its own
// canonical-JSON encoder and CID function ("sha256-" + hex of sha256 over
// canonical bytes).
//
// Layers:
//
//   - schema.go   — Definition/Place/Transition/Effect: the validated,
//     immutable-by-CID definition format an author (human or LLM) writes as
//     JSON.
//   - guard.go    — the restricted typed predicate AST for transition guards,
//     its evaluator (total: type errors are guard-false-with-reason, never a
//     panic), and helpers.
//   - validate.go — Validate: a structured code+path error report written for
//     an author that is malicious-by-incompetence, so an agent loop can repair
//     and resubmit.
//   - run.go      — Token/Marking/Run/Firing: the small, serializable run
//     state. The marking IS the checkpoint; resume = load a Run.
//   - step.go     — Step: one deterministic firing per call, enabled
//     transitions ordered by (priority, transition id), budgets enforced,
//     effects injected. No goroutines, no concurrent marking mutation.
//   - simulate.go — Simulate: dry-run preview with stub effects and auto-true
//     gates, producing a firing trace and required-capability lists.
//
// No I/O happens in this package.
package weft
