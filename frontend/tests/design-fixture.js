// Real editor and inspector with an in-memory transport and local test art.
import { mount, unmount } from 'svelte'
import { setTransport } from '@wailsio/runtime'
import Workspace from '../src/lib/design/DesignWorkspace.svelte'
import { renderDesignImage } from '../src/lib/design/canvasRenderer'
import DesignCard from '../src/lib/design/DesignCard.svelte'
import Inspector from '../src/lib/design/DesignInspector.svelte'
import '../src/app.css'

function landscape(kind) {
  const canvas = document.createElement('canvas')
  canvas.width = 800
  canvas.height = 640
  const c = canvas.getContext('2d')
  if (kind !== 'subject') {
    const sky = c.createLinearGradient(0, 0, 160, 650)
    for (const [stop, color] of [
      [0, '#124c78'],
      [0.48, '#fa8960'],
      [0.72, '#ffcf7b'],
      [1, '#c33b42'],
    ])
      sky.addColorStop(stop, color)
    c.fillStyle = sky
    c.fillRect(0, 0, 800, 640)
    c.fillStyle = '#fff3b0'
    c.beginPath()
    c.arc(555, 245, 98, 0, 2 * Math.PI)
    c.fill()
    c.fillStyle = '#31618a'
    c.fill(new Path2D('M0,390 L90,317 L204,395 L350,270 L575,420 L700,305 L800,365 V640 H0 Z'))
    c.fillStyle = '#143255'
    c.fill(new Path2D('M0,360 Q200,560 420,440 L710,367 L800,260 V640 H0 Z'))
    c.fillStyle = '#407e98'
    c.fillRect(0, 490, 800, 150)
    for (let i = 0; i < 42; i++) {
      c.fillStyle = 'rgba(255,218,165,.65)'
      c.fillRect(494 + Math.sin(i * 13) * 48, 490 + i * 3.5, 85 + Math.cos(i) * 70, 1.8)
    }
  }
  if (kind !== 'background') {
    c.fillStyle = '#102038'
    c.fill(new Path2D('M0,490 Q70,470 240,553 T600,640 H0Z'))
    for (const [x, y, s] of [
      [90, 494, 1],
      [160, 534, 0.56],
      [252, 565, 0.78],
      [322, 586, 0.42],
    ]) {
      c.save()
      c.translate(x, y)
      c.scale(s, s)
      c.fill(
        new Path2D(
          'M-9,0 V-35 H-96 L-42,-113 H-72 L-25,-185 H-46 L0,-285 L46,-185 H25 L72,-113 H42 L96,-35 H9 V0Z',
        ),
      )
      c.restore()
    }
  }
  return { mime: 'image/png', data: canvas.toDataURL().split(',')[1] }
}
const art = { photo: landscape('all'), background: landscape('background'), subject: landscape('subject') }
const native = (id, name, kind) => ({
  id,
  kind,
  name,
  x: 0,
  y: 0,
  width: 800,
  height: 640,
  visible: true,
  opacity: 1,
})
const doc = {
  id: 'design',
  version: 1,
  scene: {
    version: 1,
    artboard: { width: 800, height: 640, backgroundColor: '#ffffff' },
    layers: [
      {
        ...native('photo', 'Mountain sunset', 'image'),
        src: 'assets/photo.png',
        mask: { kind: 'alpha', maskSrc: 'assets/photo.png' },
      },
      { ...native('caption', 'ދިވެހި ބަހުން', 'text'), visible: false },
      { ...native('card', 'Registration / card', 'rect'), visible: false },
      { ...native('title', 'Lessonplans / heading', 'text'), visible: false },
    ],
  },
}
const methods = {
  GetDesign: () => doc,
  ListHarnesses: () =>
    window.empty
      ? []
      : [{ id: 'openrouter', label: 'OpenRouter', source: 'plugin', image: true, available: true }],
  ListModels: () => [
    {
      id: 'google/gemini-3.1-flash-image-preview',
      label: 'Gemini 3.1 Flash Image',
      image: true,
      imageEdit: true,
      supportsImageConfig: true,
    },
    ...(window.missingNano ? [] : [{
      id: 'google/gemini-nano-banana-3',
      label: 'Google: Nano Banana 3',
      image: true,
      imageEdit: true,
      supportsImageConfig: true,
    }]),
  ],
  ApplyDesignOps: (_id, version, ops) => {
    for (const op of ops) {
      if (op.op === 'restore_scene') doc.scene = op.scene
      else
        Object.assign(
          doc.scene.layers.find((l) => l.id === op.id),
          op.patch,
        )
    }
    doc.version = version + 1
    return doc
  },
  GenerateDesignImages: async (_id, layer, version, req) => {
    window.lastRequest = req
    if (window.fail) throw Error('Image model unavailable')
    if (window.stall) await new Promise((r) => setTimeout(r, 1200))
    return { images: [art.background, art.subject], planes: req.planes }
  },
  ApplyDesignImages: (_id, layer, version, output) => {
    window.output = output
    window.pickedSubject = output.images[0].data === art.subject.data
    const original = structuredClone(doc.scene)
    const source = doc.scene.layers[0]
    if (output.mode === 'cutouts') {
      if (output.hideSource) source.visible = false
      doc.scene.layers.splice(
        1,
        0,
        ...output.names.map((name, i) => ({
          ...source,
          name,
          id: 'cut' + i,
          parentId: 'group',
          visible: true,
          src: i ? 'assets/subject.png' : 'assets/background.png',
          mask: undefined,
        })),
        native('group', output.groupName, 'group'),
      )
    } else source.src = window.pickedSubject ? 'assets/subject.png' : 'assets/background.png'
    doc.version = version + 1
    return { ...doc, inverse: [{ op: 'restore_scene', scene: original }] }
  },
}
setTransport({
  async call(object, method, name, args) {
    if (object !== 0) return false
    const fn = methods[__METHODS__[args.methodID]]
    return structuredClone((await fn?.(...JSON.parse(JSON.stringify(args.args)))) ?? [])
  },
})
const originalSrc = Object.getOwnPropertyDescriptor(HTMLImageElement.prototype, 'src')
Object.defineProperty(HTMLImageElement.prototype, 'src', {
  ...originalSrc,
  set(value) {
    const key = /edzet-media\/assets\/(\w+)\.png/.exec(value)?.[1]
    originalSrc.set.call(this, key ? 'data:image/png;base64,' + art[key].data : value)
  },
})
const root = document.querySelector('#app')
root.className = 'app'
root.style.cssText = 'display:flex;color-scheme:light'
const noop = () => {}
const w = mount(Workspace, {
  target: root,
  props: { documentId: doc.id, listedVersion: 1, oninspect: showInspector, onhistory: noop, onexported: noop },
})
const side = document.createElement('div')
side.style.cssText = 'display:flex;flex:0 0 clamp(265px,26vw,352px);min-width:0;background:var(--surface)'
const d = w.controller()
let inspector
function showInspector() {
  if (!inspector) {
    root.append(side)
    inspector = mount(Inspector, { target: side, props: { d } })
  }
}
window.closeInspector = async () => {
  await unmount(inspector)
  inspector = undefined
  side.remove()
}
showInspector()
window.d = d

window.renderParity = async () => {
  const target = document.createElement('div')
  root.append(target)
  target.hidden = true
  const component = mount(DesignCard, { target, props: { scene: d.scene } })
  const exported = await renderDesignImage(d.scene, 'png', { scale: 1 })
  const card = target.querySelector('canvas')
  for (let i = 0; i < 60 && card.width !== 800; i++) await new Promise(requestAnimationFrame)
  const stage = root.querySelector('.stage canvas')
  d.zoom = 800 / stage.getBoundingClientRect().width
  for (let i = 0; i < 60 && stage.width !== 800; i++) await new Promise(requestAnimationFrame)
  const same = card.toDataURL() === stage.toDataURL() && card.toDataURL().split(',')[1] === exported.data
  d.zoom = 1
  await unmount(component)
  target.remove()
  return same
}
