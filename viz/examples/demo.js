// Static example gallery for weft-viz: loads the example workflow definitions
// and plays hand-authored marking frames through mountPetriNet. No build step;
// serve this directory over HTTP (ES modules + fetch need http://).
import { mountPetriNet } from '../index.js'

const SCENES = [
  {
    file: './workflows/purchase-approval.json',
    title: 'Purchase Approval',
    description:
      'Linear flow with a human gate: request → prepare → gate approve → execute. The gate parks the run until an approver signs it.',
    frames: [
      { label: 'Initial marking — one input token in request', marking: { request: 1 } },
      { label: 'prepare fired — prepared holds the request', marking: { prepared: 1 }, active: 'prepare' },
      { label: 'approve fired (gate approved) — approved holds the request', marking: { approved: 1 }, active: 'approve' },
      { label: 'execute fired — done', marking: { done: 1 }, active: 'execute' },
    ],
  },
  {
    file: './workflows/nightly-report.json',
    title: 'Nightly Report',
    description:
      'A three-step linear pipeline: collect metrics for a topic, summarize them, publish the report.',
    frames: [
      { label: 'Initial marking — topic input token', marking: { topic: 1 } },
      { label: 'collect fired — metrics in collected', marking: { collected: 1 }, active: 'collect' },
      { label: 'summarize fired — summary token', marking: { summary: 1 }, active: 'summarize' },
      { label: 'publish fired — done', marking: { published: 1 }, active: 'publish' },
    ],
  },
  {
    file: './workflows/batch-import.json',
    title: 'Batch Import (loop)',
    description:
      'A classic token loop: fetch a page, extract ids, parse the JSON report into an ids array, apply the non-empty batch and re-arm the search via the go token; an empty ids array routes to finish.',
    frames: [
      { label: 'Initial marking — go, source and target tokens', marking: { go: 1, source: 1, target: 1 } },
      { label: 'fetch_batch fired — page token (source/target carried forward)', marking: { page: 1, source: 1, target: 1 }, active: 'fetch_batch' },
      { label: 'extract_ids fired — report token', marking: { report: 1, source: 1, target: 1 }, active: 'extract_ids' },
      { label: 'parse_ids fired — ids array extracted via path', marking: { ids: 1, source: 1, target: 1 }, active: 'parse_ids' },
      { label: 'apply_batch fired — go re-emitted, loop re-armed', marking: { go: 1, source: 1, target: 1 }, active: 'apply_batch' },
      {
        label: 'finish fired on empty ids — all tokens drained to done',
        marking: { done: 1 },
        active: 'finish',
      },
    ],
  },
]

const slugOf = (scene) => scene.file.split('/').pop().replace(/\.json$/, '')

async function loadScene(scene) {
  const res = await fetch(scene.file)
  if (!res.ok) throw new Error(`${scene.file}: HTTP ${res.status}`)
  return res.json()
}

function buildScene(def, scene, initialFrame = 1) {
  const card = document.createElement('article')
  card.className = 'scene'

  const head = document.createElement('header')
  const h2 = document.createElement('h2')
  h2.textContent = scene.title
  const p = document.createElement('p')
  p.textContent = scene.description
  head.append(h2, p)

  const net = document.createElement('div')
  net.className = 'net'
  const viz = mountPetriNet(net, { definition: def, marking: scene.frames[0].marking })

  const controls = document.createElement('div')
  controls.className = 'controls'
  const prev = document.createElement('button')
  prev.textContent = '◀ Prev'
  const next = document.createElement('button')
  next.textContent = 'Next ▶'
  const play = document.createElement('button')
  play.textContent = 'Play'
  const label = document.createElement('span')
  label.className = 'frame-label'

  let index = 0
  let timer = null
  function show(i) {
    index = (i + scene.frames.length) % scene.frames.length
    const frame = scene.frames[index]
    viz.update({ definition: def, marking: frame.marking || {}, active: frame.active || '' })
    label.textContent = `Frame ${index + 1}/${scene.frames.length} — ${frame.label}`
  }
  function stop() {
    if (timer) clearInterval(timer)
    timer = null
    play.textContent = 'Play'
  }
  function togglePlay() {
    if (timer) {
      stop()
      return
    }
    play.textContent = 'Pause'
    timer = setInterval(() => show(index + 1), 1500)
  }
  prev.addEventListener('click', () => {
    stop()
    show(index - 1)
  })
  next.addEventListener('click', () => {
    stop()
    show(index + 1)
  })
  play.addEventListener('click', togglePlay)

  controls.append(prev, next, play, label)
  card.append(head, net, controls)
  show(Number.isFinite(initialFrame) ? initialFrame : 0)
  return card
}

async function main() {
  const root = document.getElementById('scenes')
  root.textContent = 'Loading examples…'
  const params = new URLSearchParams(location.search)
  const embed = params.has('embed')
  if (embed) document.body.classList.add('embed')
  const only = params.get('scene')
  const frameParam = Number.parseInt(params.get('frame') ?? '1', 10)
  const scenes = only ? SCENES.filter((s) => slugOf(s) === only) : SCENES
  try {
    const defs = await Promise.all(scenes.map((s) => loadScene(s)))
    root.textContent = ''
    scenes.forEach((scene, i) => root.appendChild(buildScene(defs[i], scene, frameParam)))
  } catch (e) {
    root.textContent = ''
    const err = document.createElement('p')
    err.className = 'err'
    err.textContent =
      `Failed to load examples: ${e.message}. Serve the weft/viz directory over HTTP ` +
      '(e.g. `python3 -m http.server 8765` from weft/viz, then open http://localhost:8765/examples/).'
    root.appendChild(err)
  }
}

main()
