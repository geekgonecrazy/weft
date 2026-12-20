import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'
import { parseDefinition, layoutPetri, shortLabel } from './layout.js'

const here = dirname(fileURLToPath(import.meta.url))
const workflowsDir = join(here, 'examples', 'workflows')
const exampleFiles = readdirSync(workflowsDir).filter((f) => f.endsWith('.json')).sort()

test('parseDefinition rejects junk and accepts JSON text or object', () => {
  assert.equal(parseDefinition(null), null)
  assert.equal(parseDefinition('not json'), null)
  assert.equal(parseDefinition({ places: [] }), null)
  const def = { places: [], transitions: [] }
  assert.equal(parseDefinition(def), def)
  assert.deepEqual(parseDefinition(JSON.stringify(def)), def)
})

test('layoutPetri is null for an invalid definition', () => {
  assert.equal(layoutPetri({ nope: true }), null)
  assert.equal(layoutPetri('{'), null)
})

test('every example workflow lays out deterministically with finite geometry', () => {
  assert.ok(exampleFiles.length >= 3, 'expected example workflows')
  for (const file of exampleFiles) {
    const raw = readFileSync(join(workflowsDir, file), 'utf8')
    const def = JSON.parse(raw)
    const a = layoutPetri(raw)
    const b = layoutPetri(def)
    assert.ok(a, `${file}: layout failed`)
    assert.deepEqual(a, b, `${file}: layout must be deterministic across text/object input`)
    assert.ok(a.width >= 360 && a.height > 0, `${file}: valid canvas size`)
    assert.equal(a.nodes.length, def.places.length + def.transitions.length)
    for (const n of a.nodes) {
      assert.ok(Number.isFinite(n.pos.x) && Number.isFinite(n.pos.y), `${file}: ${n.key} position`)
    }
    for (const e of a.edges) {
      assert.ok(Number.isFinite(e.x1) && Number.isFinite(e.y2), `${file}: edge geometry`)
    }
    const keys = new Set(a.nodes.map((n) => n.key))
    for (const e of a.edges) {
      assert.ok(keys.has(e.from) && keys.has(e.to), `${file}: dangling edge`)
    }
  }
})

test('cyclic batch-import example still lays out on a cycle-safe DAG', () => {
  const raw = readFileSync(join(workflowsDir, 'batch-import.json'), 'utf8')
  const model = layoutPetri(raw)
  assert.ok(model.edges.length > 0)
  assert.ok(model.nodes.some((n) => n.kind === 'transition' && n.effectKind === 'noop'))
  assert.ok(model.nodes.some((n) => n.kind === 'place' && n.isInput))
})

test('shortLabel truncates with ellipsis', () => {
  assert.equal(shortLabel('short', 10), 'short')
  assert.equal(shortLabel('quite-long-transition-name', 10), 'quite-lon…')
  assert.equal(shortLabel('', 5), '')
})
