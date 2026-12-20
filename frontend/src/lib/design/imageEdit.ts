import type { Harness, Model } from '../api/ai'

export const ratios = ['1:1', '4:5', '3:4', '2:3', '16:9', '9:16', '3:2', '4:3', '5:4', '21:9']

export function matchRatio({ width, height }: { width: number; height: number }) {
  const distance = (ratio: string) => {
    const [x, y] = ratio.split(':').map(Number)
    return Math.abs(Math.log((width * y) / (height * x)))
  }
  return ratios.reduce((a, b) => (distance(a) <= distance(b) ? a : b))
}

export const actions = [
  ['edit', 'Edit Layer', ''],
  [
    'relight',
    'Relight & Color Match',
    'Match the lighting, shadows and color palette of this layer to the artboard.',
  ],
  ['inpaint', 'Inpaint Masked Region', 'Retouch the masked region to blend naturally with its surroundings.'],
  [
    'extract_layer',
    'Isolate Subject',
    'Isolate the main subject with clean edges on a transparent background. Preserve its position and scale.',
  ],
  [
    'remove_bg',
    'Remove Background',
    'Remove the background, keeping all foreground detail and transparency around fine edges.',
  ],
  ['decompose', 'Decompose into Layers', 'Separate the image into editable, aligned cutout layers.'],
  [
    'variations',
    'Generate Variations',
    'Create a distinct variation while preserving the subject, composition and framing.',
  ],
  [
    'style_transfer',
    'Style Transfer',
    'Restyle the layer to match the artboard while keeping the subject and composition intact.',
  ],
  [
    'upscale',
    'Upscale & Enhance',
    'Enhance resolution, edges and fine textures without changing the composition.',
  ],
] as const

export type EditModel = { harness: string; model: string; label: string; native: boolean }

export const isSplitModel = (m: EditModel) =>
  m.harness === 'openrouter' && m.model === 'google/gemini-nano-banana-3'

function rank(m: EditModel) {
  if (m.harness !== 'openrouter') return m.native ? 3 : 4
  if (m.model.startsWith('google/gemini-nano-banana-')) return 0
  if (/^google\/gemini-(3\.1-flash|3-pro|2\.5-flash)-image/.test(m.model)) return 1
  return 2
}

export async function editModels(providers: Harness[], list: (id: string) => PromiseLike<Model[] | null>) {
  const choices = await Promise.all(
    providers
      .filter((h) => h.available && h.image)
      .map(async (h) => {
        const native = h.source === 'plugin'
        const models = await Promise.resolve(list(h.id)).catch(() => null)
        const available = (models ?? []).filter((m) => m.id && (!native || m.imageEdit))
        if (!native) available.unshift({ id: '', label: 'Default' })
        return available.map((m) => ({ harness: h.id, model: m.id, label: h.label + ' · ' + m.label, native }))
      }),
  )
  return choices.flat().sort((a, b) => rank(a) - rank(b) || Number(isSplitModel(b)) - Number(isSplitModel(a)))
}
