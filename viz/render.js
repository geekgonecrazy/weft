// Framework-agnostic SVG renderer for a Weft Petri net.
//
// mountPetriNet(container, { definition, marking, active, theme }) creates an
// SVG inside container and returns { update(next), destroy(), svg, layout }.
// No framework dependencies, no innerHTML: all labels are added with
// createTextNode so definition strings cannot inject markup.
//
// `marking` accepts a place -> count map, a place -> token[] map, or a
// serialized weft.Marking. `active` is the transition id to highlight.
// `theme` is an optional map of CSS custom properties (e.g. {'--wv-bg': ...}).

import { layoutPetri, shortLabel } from './layout.js'
import { normalizeMarking } from './marking.js'

const SVG_NS = 'http://www.w3.org/2000/svg'
let markerSeq = 0

const STYLE = `
.weft-viz {
  --wv-bg: #0d1117;
  --wv-border: #21262d;
  --wv-arc: #484f58;
  --wv-place-stroke: #8b949e;
  --wv-input-stroke: #58a6ff;
  --wv-token-fill: #238636;
  --wv-token-stroke: #7ee787;
  --wv-token-text: #7ee787;
  --wv-trans-fill: #161b22;
  --wv-trans-stroke: #6e7681;
  --wv-trans-label: #c9d1d9;
  --wv-sub: #6e7681;
  --wv-label: #8b949e;
  --wv-active-fill: #2a1f00;
  --wv-active-stroke: #d29922;
  background: var(--wv-bg);
  border: 1px solid var(--wv-border);
  border-radius: 8px;
  display: block;
  max-width: none;
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
}
.weft-viz .wv-arc { stroke: var(--wv-arc); stroke-width: 1.4; }
.weft-viz .wv-arrow-head { fill: var(--wv-arc); }
.weft-viz .wv-place-circle { fill: var(--wv-bg); stroke: var(--wv-place-stroke); stroke-width: 1.5; }
.weft-viz .wv-place-input .wv-place-circle { stroke: var(--wv-input-stroke); stroke-dasharray: 4 3; }
.weft-viz .wv-place-occupied .wv-place-circle { stroke: var(--wv-token-stroke); fill: #0d2818; }
.weft-viz .wv-token-circle { fill: var(--wv-token-fill); stroke: var(--wv-token-stroke); stroke-width: 1; }
.weft-viz .wv-token-count { fill: var(--wv-token-text); font-size: 11px; font-weight: 700; font-family: monospace; }
.weft-viz .wv-node-label { fill: var(--wv-label); font-size: 9px; }
.weft-viz .wv-trans-rect { fill: var(--wv-trans-fill); stroke: var(--wv-trans-stroke); stroke-width: 1.5; }
.weft-viz .wv-trans-label { fill: var(--wv-trans-label); font-size: 8.5px; font-weight: 600; font-family: monospace; }
.weft-viz .wv-trans-sub { fill: var(--wv-sub); font-size: 7.5px; font-family: monospace; }
.weft-viz .wv-transition-active .wv-trans-rect {
  fill: var(--wv-active-fill);
  stroke: var(--wv-active-stroke);
  stroke-width: 2;
  animation: wv-trans-flash 0.7s ease-out;
}
@keyframes wv-trans-flash {
  0% { stroke: #f2cc60; fill: #3d2f00; }
  100% { stroke: var(--wv-active-stroke); fill: var(--wv-active-fill); }
}
`

export function mountPetriNet(container, options = {}) {
  if (!container || typeof container.appendChild !== 'function') {
    throw new Error('mountPetriNet requires a DOM element container')
  }
  const doc = container.ownerDocument || container
  const state = {
    definition: options.definition ?? null,
    marking: options.marking ?? {},
    active: options.active ?? '',
  }

  const wrap = doc.createElement('div')
  wrap.className = 'wv-scroll'
  wrap.style.overflowX = 'auto'

  const empty = doc.createElement('div')
  empty.className = 'wv-empty'
  empty.textContent = 'no renderable workflow definition'
  empty.style.cssText = 'color:#6e7681;font-size:12px;padding:10px;display:none;'

  const svg = doc.createElementNS(SVG_NS, 'svg')
  svg.setAttribute('class', 'weft-viz')
  svg.setAttribute('role', 'img')
  svg.setAttribute('aria-label', 'workflow Petri net')
  if (options.theme && typeof options.theme === 'object') {
    for (const [k, v] of Object.entries(options.theme)) svg.style.setProperty(k, v)
  }

  const styleEl = doc.createElementNS(SVG_NS, 'style')
  styleEl.textContent = STYLE
  svg.appendChild(styleEl)

  const markerId = 'wv-arrow-' + ++markerSeq
  const defs = doc.createElementNS(SVG_NS, 'defs')
  const marker = doc.createElementNS(SVG_NS, 'marker')
  marker.setAttribute('id', markerId)
  marker.setAttribute('viewBox', '0 0 10 10')
  marker.setAttribute('refX', '8')
  marker.setAttribute('refY', '5')
  marker.setAttribute('markerWidth', '6')
  marker.setAttribute('markerHeight', '6')
  marker.setAttribute('orient', 'auto-start-reverse')
  const markerPath = doc.createElementNS(SVG_NS, 'path')
  markerPath.setAttribute('d', 'M0,0 L10,5 L0,10 z')
  markerPath.setAttribute('class', 'wv-arrow-head')
  marker.appendChild(markerPath)
  defs.appendChild(marker)
  svg.appendChild(defs)

  const content = doc.createElementNS(SVG_NS, 'g')
  svg.appendChild(content)

  wrap.appendChild(svg)
  wrap.appendChild(empty)
  container.appendChild(wrap)

  let model = null

  function svgEl(tag, attrs) {
    const node = doc.createElementNS(SVG_NS, tag)
    if (attrs) for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, String(v))
    return node
  }
  function svgText(tag, attrs, text) {
    const node = svgEl(tag, attrs)
    node.appendChild(doc.createTextNode(text))
    return node
  }
  const toolName = (tool) => (tool ? tool.split('.').pop() : '')

  function render() {
    model = layoutPetri(state.definition)
    if (!model) {
      svg.style.display = 'none'
      empty.style.display = 'block'
      return
    }
    svg.style.display = 'block'
    empty.style.display = 'none'
    while (content.firstChild) content.removeChild(content.firstChild)

    svg.setAttribute('viewBox', `0 0 ${model.width} ${model.height}`)
    svg.setAttribute('width', String(Math.max(model.width, 360)))
    svg.setAttribute('height', String(model.height))

    for (const e of model.edges) {
      content.appendChild(
        svgEl('line', {
          x1: e.x1, y1: e.y1, x2: e.x2, y2: e.y2,
          class: 'wv-arc', 'marker-end': `url(#${markerId})`,
        }),
      )
    }

    const counts = normalizeMarking(state.marking)
    for (const n of model.nodes) {
      if (n.kind === 'place') {
        const count = counts[n.id] || 0
        const cls = ['wv-place']
        if (n.isInput) cls.push('wv-place-input')
        if (count > 0) cls.push('wv-place-occupied')
        const g = svgEl('g', {
          class: cls.join(' '),
          transform: `translate(${n.pos.x},${n.pos.y})`,
        })
        const title = doc.createElementNS(SVG_NS, 'title')
        title.appendChild(
          doc.createTextNode(
            `${n.id} (${n.type})${n.isInput ? ' · input' : ''}${count ? ` · ${count} token${count > 1 ? 's' : ''}` : ''}`,
          ),
        )
        g.appendChild(title)
        g.appendChild(svgEl('circle', { r: 20, class: 'wv-place-circle' }))
        if (count > 0) {
          g.appendChild(svgEl('circle', { r: 12.5, class: 'wv-token-circle' }))
          g.appendChild(
            svgText('text', { class: 'wv-token-count', 'text-anchor': 'middle', y: 4 }, String(count)),
          )
        }
        g.appendChild(
          svgText('text', { class: 'wv-node-label', 'text-anchor': 'middle', y: 35 }, shortLabel(n.id, 16)),
        )
        content.appendChild(g)
      } else {
        const cls = ['wv-transition']
        if (state.active === n.id) cls.push('wv-transition-active')
        const g = svgEl('g', {
          class: cls.join(' '),
          transform: `translate(${n.pos.x},${n.pos.y})`,
        })
        const title = doc.createElementNS(SVG_NS, 'title')
        title.appendChild(
          doc.createTextNode(
            `${n.id} · ${n.effectKind}${n.tool ? ' ' + n.tool : ''}${n.priority ? ' · priority ' + n.priority : ''}`,
          ),
        )
        g.appendChild(title)
        g.appendChild(svgEl('rect', { x: -38, y: -18, width: 76, height: 36, rx: 7, class: 'wv-trans-rect' }))
        g.appendChild(
          svgText('text', { class: 'wv-trans-label', 'text-anchor': 'middle', y: 2.5 }, shortLabel(n.id, 12)),
        )
        const sub = n.tool ? toolName(n.tool) : n.effectKind
        if (sub) {
          g.appendChild(
            svgText('text', { class: 'wv-trans-sub', 'text-anchor': 'middle', y: 13 }, shortLabel(sub, 14)),
          )
        }
        content.appendChild(g)
      }
    }
  }

  function update(next = {}) {
    if (Object.hasOwn(next, 'definition')) state.definition = next.definition
    if (Object.hasOwn(next, 'marking')) state.marking = next.marking ?? {}
    if (Object.hasOwn(next, 'active')) state.active = next.active ?? ''
    if (next.theme && typeof next.theme === 'object') {
      for (const [k, v] of Object.entries(next.theme)) svg.style.setProperty(k, v)
    }
    render()
  }

  render()

  return {
    update,
    destroy() {
      wrap.remove()
    },
    get svg() {
      return svg
    },
    get layout() {
      return model
    },
  }
}
