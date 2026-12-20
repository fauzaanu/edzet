import assert from 'node:assert/strict'
import { test } from 'node:test'
import { adjustPixels, paint } from '../../internal/design/draw.js'
import { panelLimit, loadWidth, saveWidth, keyWidth, clampWidth, widthKey } from '../src/lib/design/layersWidth.ts'
import { actions, editModels, isSplitModel, matchRatio } from '../src/lib/design/imageEdit.ts'

test('layers width is validated, clamped responsively and reset with the keyboard', () => {
  const old = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const store = new Map()
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: (k) => store.get(k), setItem: (k, v) => store.set(k, v) },
  })
  try {
    for (const value of [null, '440.5', '20', 'x', '99999', 'Infinity']) {
      store.set(widthKey, value)
      assert.equal(loadWidth(), 256)
    }
    saveWidth(340)
    assert.equal(loadWidth(), 340)
    assert.equal(panelLimit(320), 256)
    assert.equal(panelLimit(400), 220)
    assert.equal(panelLimit(475), 256)
    assert.equal(panelLimit(600), 280)
    assert.equal(panelLimit(1024), 440)
    assert.equal(clampWidth(150, 440), 180)
    assert.equal(clampWidth(500, 350), 350)
    for (const [key, expected] of Object.entries({
      Home: 180,
      End: 350,
      Enter: 256,
      ArrowRight: 350,
      ArrowLeft: 328,
    }))
      assert.equal(keyWidth(key, 340, 350), expected)
    assert.equal(keyWidth('ArrowLeft', 180, 440), 180)
  } finally {
    if (old) Object.defineProperty(globalThis, 'localStorage', old)
    else delete globalThis.localStorage
  }
})

function pixel(rgb, effects) {
  const data = new Uint8ClampedArray([...rgb, 117])
  adjustPixels({ data, width: 1, height: 1 }, effects)
  assert.equal(data[3], 117)
  return Array.from(data.slice(0, 3))
}

test('duotone uses Rec.709 and distinguishes omitted, zero and disabled intensities', () => {
  const duotone = { enabled: true, shadow: '#123', highlight: '#fed' }
  assert.deepEqual(pixel([0, 0, 0], { duotone }), [17, 34, 51])
  assert.deepEqual(pixel([255, 255, 255], { duotone }), [255, 238, 221])
  assert.deepEqual(pixel([255, 0, 0], { duotone: { shadow: '#000', highlight: '#fff' } }), [54, 54, 54])
  for (const patch of [{ enabled: false }, { intensity: 0 }])
    assert.deepEqual(pixel([20, 50, 10], { duotone: { ...duotone, ...patch } }), [20, 50, 10])
  assert.deepEqual(pixel([255, 0, 0], { duotone: { dark: '#000', light: '#fff' } }), [255, 0, 0])
})

test('grading weights, white balance, tone, vignette and filters are deterministic', () => {
  const colorGrade = { shadows: '#f00', midtones: '#0f0', highlights: '#00f' }
  assert.deepEqual(pixel([0, 0, 0], { colorGrade }), [128, 0, 0])
  assert.deepEqual(pixel([255, 255, 255], { colorGrade }), [128, 128, 255])
  assert.deepEqual(pixel([128, 128, 128], { colorGrade: { midtones: '#0f0' } }), [64, 191, 64])
  assert.deepEqual(pixel([128, 128, 128], { colorGrade: { ...colorGrade, intensity: 0 } }), [128, 128, 128])
  assert.deepEqual(pixel([128, 128, 128], { temperature: 100 }), [176, 136, 80])
  assert.deepEqual(pixel([255, 0, 0], { grayscale: 1 }), [54, 54, 54])
  assert.deepEqual(pixel([64, 24, 100], { invert: 1 }), [191, 231, 155])
  for (const key of [
    'exposure',
    'hue',
    'highlights',
    'shadows',
    'tint',
    'sepia',
    'brightness',
    'contrast',
    'saturation',
    'vibrance',
  ]) {
    const rgb = [71, 91, 131]
    assert.notDeepEqual(
      pixel(rgb, {
        [key]: key === 'sepia' ? 1 : ['exposure', 'brightness', 'contrast', 'saturation'].includes(key) ? 2.5 : 40,
      }),
      rgb,
      key,
    )
  }
  const data = new Uint8ClampedArray(5 * 5 * 4).fill(180)
  adjustPixels({ data, width: 5, height: 5 }, { vignette: 1 })
  assert.ok(data[0] < data[48])
  assert.equal(data[48], 180)
  assert.equal(data[3], 180)
})

test('effect cache follows decoded image, dimensions, crop and parameters, ignoring position', () => {
  let reads = 0
  function canvas() {
    return {
      getContext() {
        return new Proxy(
          {
            canvas: this,
            getImageData() {
              reads++
              return { data: new Uint8ClampedArray([80, 90, 120, 255]), width: 1, height: 1 }
            },
          },
          { get: (obj, k) => obj[k] ?? (() => {}) },
        )
      },
    }
  }
  const old = globalThis.document
  globalThis.document = { createElement: canvas }
  try {
    const layer = {
      kind: 'image',
      id: 'img',
      x: 0,
      y: 0,
      width: 40,
      height: 40,
      src: 'photo',
      effects: { temperature: 12 },
    }
    const img = () => ({ naturalWidth: 80, naturalHeight: 70 })
    const images = new Map([['photo', img()]])
    const draw = (scale) =>
      paint(canvas(), { artboard: { width: 80, height: 80 }, layers: [layer] }, images, {}, {}, { scale })
    draw(1)
    layer.x = 15
    draw(0.5)
    assert.equal(reads, 1)
    layer.effects.temperature = 30
    draw(1)
    layer.width++
    draw(1)
    layer.cropX = 0.3
    draw(1)
    images.set('photo', img())
    draw(1)
    assert.equal(reads, 5)
  } finally {
    globalThis.document = old
  }
})

test('AI Edit matches aspect, prioritizes Gemini, and excludes output-only or unconfigured models', async () => {
  assert.equal(matchRatio({ width: 1080, height: 1920 }), '9:16')
  assert.equal(matchRatio({ width: 400, height: 501 }), '4:5')
  const choices = await editModels(
    [
      { id: 'codex', image: true, available: true },
      { id: 'paint', source: 'plugin', image: true, available: true },
      { id: 'openrouter', source: 'plugin', image: true, available: true },
      { id: 'other', image: true, available: false },
    ],
    async (id) =>
      id !== 'openrouter'
        ? id === 'codex' ? [] : [{ id: 'google/gemini-nano-banana-3', imageEdit: true }]
        : [
            { id: 'generate', image: true },
            { id: 'other-editor', imageEdit: true },
            { id: 'google/gemini-3-pro-image-preview', imageEdit: true },
            { id: 'google/gemini-nano-banana-2.1', imageEdit: true },
            { id: 'google/gemini-nano-banana-3', imageEdit: true },
          ],
  )
  assert.deepEqual(
    choices.map((c) => [c.harness, c.model]),
    [
      ['openrouter', 'google/gemini-nano-banana-3'],
      ['openrouter', 'google/gemini-nano-banana-2.1'],
      ['openrouter', 'google/gemini-3-pro-image-preview'],
      ['openrouter', 'other-editor'],
      ['paint', 'google/gemini-nano-banana-3'],
      ['codex', ''],
    ],
  )
  assert.deepEqual(choices.filter(isSplitModel), [choices[0]])
  assert.ok(actions.some(([id]) => id === 'decompose'))
})
