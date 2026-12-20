// Petri-net model + deterministic auto-layout for Weft workflow definitions.
//
// Pure data: no DOM, no dependencies. Consumes a `weft.workflow.v1` definition
// (object or JSON text) and produces positioned place/transition nodes and
// directed arcs suitable for any renderer.
//
// Layout is a left-to-right layered graph: DFS classifies cycle (back) edges,
// the remaining DAG is ranked by longest path, and nodes in a rank are stacked
// vertically around the centre line. It is deterministic for a given
// definition (so live marking updates never make the graph jump around).

export function parseDefinition(def) {
  if (!def) return null
  if (typeof def === 'string') {
    try {
      def = JSON.parse(def)
    } catch {
      return null
    }
  }
  if (!def || !Array.isArray(def.places) || !Array.isArray(def.transitions)) return null
  return def
}

export function layoutPetri(defInput) {
  const def = parseDefinition(defInput)
  if (!def) return null

  const inputNames = new Set((def.inputs || []).map((i) => i.name))
  const nodes = []
  const order = new Map()
  const placeByID = new Map()
  const transByID = new Map()

  function addNode(n) {
    n.index = nodes.length
    order.set(n.key, nodes.length)
    nodes.push(n)
    return n
  }
  for (const p of def.places) {
    const n = addNode({
      key: 'p:' + p.id,
      kind: 'place',
      id: p.id,
      type: p.type || 'any',
      isInput: inputNames.has(p.id),
    })
    placeByID.set(p.id, n)
  }
  for (const t of def.transitions) {
    const n = addNode({
      key: 't:' + t.id,
      kind: 'transition',
      id: t.id,
      effectKind: t.effect?.kind || 'noop',
      tool: t.effect?.tool || '',
      priority: t.priority || 0,
    })
    transByID.set(t.id, n)
  }

  const edges = []
  const adj = new Map(nodes.map((n) => [n.key, []]))
  const edgeSeen = new Set()
  function addEdge(from, to, dir) {
    if (!from || !to) return
    const key = from.key + '>' + to.key
    if (edgeSeen.has(key)) return
    edgeSeen.add(key)
    edges.push({ from: from.key, to: to.key, dir })
    adj.get(from.key).push(to.key)
  }
  for (const t of def.transitions) {
    const tn = transByID.get(t.id)
    for (const a of t.in || []) addEdge(placeByID.get(a.place), tn, 'in')
    for (const a of t.out || []) addEdge(tn, placeByID.get(a.place), 'out')
  }

  // Break cycles by DFS back edges; the rest is a DAG we can rank.
  const state = new Map() // 1 visiting, 2 done
  const forward = new Map(nodes.map((n) => [n.key, []]))
  function dfs(u) {
    state.set(u, 1)
    for (const v of adj.get(u)) {
      if (state.get(v) === 1) continue // back edge — ignored for ranking
      if (!forward.get(u).includes(v)) forward.get(u).push(v)
      if (!state.get(v)) dfs(v)
    }
    state.set(u, 2)
  }
  for (const n of nodes) if (!state.get(n.key)) dfs(n.key)

  // Longest-path ranks over the acyclic forward edges.
  const indeg = new Map(nodes.map((n) => [n.key, 0]))
  for (const n of nodes) {
    for (const v of forward.get(n.key)) indeg.set(v, indeg.get(v) + 1)
  }
  const rank = new Map(nodes.map((n) => [n.key, 0]))
  const queue = nodes
    .filter((n) => indeg.get(n.key) === 0)
    .map((n) => n.key)
    .sort((a, b) => order.get(a) - order.get(b))
  while (queue.length) {
    queue.sort((a, b) => order.get(a) - order.get(b))
    const u = queue.shift()
    for (const v of forward.get(u)) {
      rank.set(v, Math.max(rank.get(v), rank.get(u) + 1))
      const d = indeg.get(v) - 1
      indeg.set(v, d)
      if (d === 0) queue.push(v)
    }
  }

  const layers = new Map()
  for (const n of nodes) {
    const r = rank.get(n.key) || 0
    if (!layers.has(r)) layers.set(r, [])
    layers.get(r).push(n)
  }
  const ranks = [...layers.keys()].sort((a, b) => a - b)
  const ranksCompact = new Map(ranks.map((r, i) => [r, i]))
  const maxRows = Math.max(1, ...ranks.map((r) => layers.get(r).length))
  const DX = 142
  const DY = 66
  const PADX = 54
  const PADY = 44
  const cols = Math.max(1, ranks.length)
  const width = Math.max(360, PADX * 2 + (cols - 1) * DX)
  const height = PADY * 2 + Math.max(0, maxRows - 1) * DY
  const centerY = height / 2

  const pos = new Map()
  for (const r of ranks) {
    const layer = layers.get(r).sort((a, b) => order.get(a.key) - order.get(b.key))
    const x = cols === 1 ? width / 2 : PADX + ranksCompact.get(r) * DX
    layer.forEach((n, i) => {
      const y = centerY + (i - (layer.length - 1) / 2) * DY
      pos.set(n.key, { x, y })
    })
  }
  for (const n of nodes) n.pos = pos.get(n.key)

  // Edge endpoints trimmed to node boundaries so arrowheads stay visible.
  const nodeByKey = new Map(nodes.map((n) => [n.key, n]))
  function borderDist(n, ux, uy) {
    if (n.kind === 'place') return 21
    const hw = 38
    const hh = 18
    const tx = ux !== 0 ? hw / Math.abs(ux) : Infinity
    const ty = uy !== 0 ? hh / Math.abs(uy) : Infinity
    return Math.min(tx, ty)
  }
  for (const e of edges) {
    const a = nodeByKey.get(e.from)
    const b = nodeByKey.get(e.to)
    if (!a || !b) continue
    const dx = b.pos.x - a.pos.x
    const dy = b.pos.y - a.pos.y
    const len = Math.hypot(dx, dy) || 1
    const ux = dx / len
    const uy = dy / len
    const d1 = borderDist(a, ux, uy)
    const d2 = borderDist(b, -ux, -uy)
    e.x1 = a.pos.x + ux * (d1 + 2)
    e.y1 = a.pos.y + uy * (d1 + 2)
    e.x2 = b.pos.x - ux * (d2 + 5)
    e.y2 = b.pos.y - uy * (d2 + 5)
  }

  return { nodes, edges, width, height }
}

export function shortLabel(s, n = 11) {
  if (!s) return ''
  return s.length > n ? s.slice(0, n - 1) + '…' : s
}
