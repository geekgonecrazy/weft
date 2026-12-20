# weft-viz

Framework-agnostic, zero-dependency client-side visualization for Weft Petri-net
workflows. It takes a `weft.workflow.v1` definition (JSON text or object) plus a
marking and renders an updatable SVG: places are circles (dashed for workflow
inputs), transitions are rounded rectangles with their effect/tool sublabel,
arcs carry arrowheads, and token counts / the last fired transition are
highlighted.

## Screenshots

| Purchase Approval (human gate) | Nightly Report (linear pipeline) |
|---|---|
| ![Purchase Approval](screenshots/purchase-approval.png) | ![Nightly Report](screenshots/nightly-report.png) |

![Batch Import token loop](screenshots/batch-import.png)

Rendered by `mountPetriNet` from the generic definitions in `examples/workflows/`;
the gallery lets you step through the markings and active transitions.

## Usage

```html
<div id="net"></div>
<script type="module">
  import { mountPetriNet } from './viz/index.js'

  const viz = mountPetriNet(document.getElementById('net'), {
    definition: workflowDefinition,       // JSON text or object
    marking: { request: 1 },              // counts, token arrays, or weft.Marking
    active: '',                           // transition id to highlight
  })

  // As a run advances (e.g. from a `workflow_step` event or Simulate trace):
  viz.update({ marking: { prepared: 1 }, active: 'prepare' })

  // Clean up when the view unmounts:
  viz.destroy()
</script>
```

`mountPetriNet(container, options)` returns `{ update(next), destroy(), svg, layout }`.
`update` accepts any subset of `{ definition, marking, active, theme }`; the
layout is deterministic per definition, so moving tokens never reshuffle the
graph.

`marking` can be any of:

- a `{ place: count }` map,
- a `{ place: token[] }` map, or
- a serialized `weft.Marking` (`{ tokens: { place: [...] } }`).

Token values are never rendered or exposed — only counts — so it is safe to
feed it the compact view a host obtains from `Marking.Counts()`.

### Theme

Pass CSS custom properties via `options.theme` (or `update({ theme })`):

```js
mountPetriNet(el, {
  definition,
  theme: { '--wv-bg': '#0f1420', '--wv-active-stroke': '#f2cc60' },
})
```

Defaults mirror a dark GitHub-like palette. Variables: `--wv-bg`, `--wv-border`,
`--wv-arc`, `--wv-place-stroke`, `--wv-input-stroke`, `--wv-token-fill`,
`--wv-token-stroke`, `--wv-token-text`, `--wv-trans-fill`, `--wv-trans-stroke`,
`--wv-trans-label`, `--wv-sub`, `--wv-label`, `--wv-active-fill`,
`--wv-active-stroke`.

## Pure helpers

```js
import { parseDefinition, layoutPetri, shortLabel, normalizeMarking } from 'weft-viz'

const model = layoutPetri(definition) // { width, height, nodes, edges } with positions
const counts = normalizeMarking(run.marking)
```

- `layoutPetri(def)` — deterministic left-to-right layered layout. Cycle edges
  are classified by DFS and ignored for ranking; nodes in a rank are stacked
  around the centre line. Useful for custom renderers, tests, or export.
- `parseDefinition(def)` — normalizes JSON text or object; returns `null` for
  anything that does not have `places` and `transitions` arrays.
- `normalizeMarking(marking)` — counts helper described above.

## Examples

`examples/workflows/` contains three generic Weft definitions:

- `purchase-approval.json` — linear flow with a human approval `gate`.
- `nightly-report.json` — three-step collect → summarize → publish pipeline.
- `batch-import.json` — a classic token loop with a `path` arc, array guard,
  and re-armed `go` token.

`examples/index.html` renders all three and steps through hand-authored
marking frames (with Play / Prev / Next). Serve the `viz` directory over HTTP
so the ES modules and JSON fetch work:

```bash
cd viz
python3 -m http.server 8765
# open http://localhost:8765/examples/
```

The example JSON files are validated by the Go test `TestVizExamplesValidate`,
so they stay real, kernel-valid Weft definitions.

## Tests

```bash
cd viz
node --test
```

## Notes

- The renderer builds everything with DOM APIs (`createElementNS` and
  `createTextNode`), never `innerHTML`, so definition strings cannot inject
  markup. Labels come from place/transition ids and tool names.
- No framework coupling: React/Vue/Svelte wrappers just call `mountPetriNet` in
  their mount lifecycle and `update`/`destroy` when props change or the
  component unmounts.
- The Go kernel stays dependency-free; `weft/viz` is plain ESM files in the
  repo and can be published independently (`weft-viz`) or consumed directly.
