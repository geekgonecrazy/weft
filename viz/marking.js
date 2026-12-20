// Marking helpers for visualization. A Weft marking carries typed tokens per
// place; a view only needs counts. Accepts either a place -> count map, a
// place -> token array map, or a serialized weft.Marking ({tokens: {...}}).

export function normalizeMarking(marking) {
  const counts = {}
  if (!marking || typeof marking !== 'object') return counts
  let source = marking
  if (source.tokens && typeof source.tokens === 'object' && !Array.isArray(source.tokens)) {
    source = source.tokens
  }
  for (const [place, value] of Object.entries(source)) {
    if (typeof value === 'number') {
      if (Number.isFinite(value) && value > 0) counts[place] = Math.floor(value)
    } else if (Array.isArray(value)) {
      if (value.length > 0) counts[place] = value.length
    }
  }
  return counts
}
