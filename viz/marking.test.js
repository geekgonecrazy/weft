import test from 'node:test'
import assert from 'node:assert/strict'
import { normalizeMarking } from './marking.js'
import * as viz from './index.js'

test('normalizeMarking accepts counts, token arrays and serialized Marking', () => {
  assert.deepEqual(normalizeMarking({ a: 2, b: 0 }), { a: 2 })
  assert.deepEqual(normalizeMarking({ a: [{ type: 'string' }, { type: 'string' }], b: [] }), { a: 2 })
  assert.deepEqual(
    normalizeMarking({ tokens: { go: [{ type: 'string', value: '1' }], idle: [] } }),
    { go: 1 },
  )
  assert.deepEqual(normalizeMarking(null), {})
  assert.deepEqual(normalizeMarking({}), {})
  assert.deepEqual(normalizeMarking({ bad: 'nope', negative: -2 }), {})
})

test('index exports the public surface', () => {
  assert.equal(typeof viz.parseDefinition, 'function')
  assert.equal(typeof viz.layoutPetri, 'function')
  assert.equal(typeof viz.shortLabel, 'function')
  assert.equal(typeof viz.normalizeMarking, 'function')
  assert.equal(typeof viz.mountPetriNet, 'function')
  assert.throws(() => viz.mountPetriNet(null), /DOM element/)
})
