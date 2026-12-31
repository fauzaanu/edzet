import type { AutoTrimOptions, AutoTrimRule, CutSegment, TrimPreset } from './types'

export const presets = ['punchy', 'balanced', 'tutorial', 'tight', 'gentle', 'raw'] as const
export const speeds = [1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]
export const categories = ['typing', 'aiThinking', 'idle', 'unfocused'] as const
export type Category = typeof categories[number]
export type TrimRules = Record<Category, AutoTrimRule> & { useVisualStatic: boolean }

// Only expose the knobs controlled here. Go inherits the remaining thresholds
// and protective buffers from the base preset, even after a custom edit.
export function presetRules(preset: TrimPreset, visual = true): TrimRules {
  const [typing, thinking, pause] = {
    punchy: [0, 0, 1500], balanced: [3, 5, 2000], tutorial: [2, 4, 2500],
    tight: [6, 8, 1200], gentle: [2.5, 4, 4000], raw: [1, 1, 2000],
  }[preset]
  const activity = (rate: number, fallback: number, beat: number): AutoTrimRule => ({
    action: rate === 1 ? 'keep' : rate ? 'speed' : 'cut',
    speed: rate > 1 ? rate : fallback, endBufferMs: beat,
  })
  const action = preset === 'raw' ? 'keep' : 'cut'
  return {
    typing: { ...activity(typing, 3, 250), scope: 'all' },
    aiThinking: activity(thinking, 4, preset === 'punchy' ? 200 : 0),
    idle: { action, speed: 4, minMs: pause },
    unfocused: { action, speed: 6 },
    useVisualStatic: visual,
  }
}

export function trimOptions(preset: TrimPreset, rules: TrimRules): AutoTrimOptions {
  const opts: AutoTrimOptions = { preset, useVisualStatic: rules.useVisualStatic }
  for (const key of categories) {
    const { action, speed, endBufferMs, ...rest } = rules[key]
    opts[key] = { ...rest, action }
    if (action === 'speed') opts[key].speed = speed
    if (action === 'cut' && endBufferMs !== undefined) opts[key].endBufferMs = endBufferMs
  }
  return opts
}

export function segmentLabel(segment: CutSegment) {
  const reason = segment.reason === 'unfocused' ? 'away' : segment.reason === 'ai_thinking' ? 'AI thinking' : segment.reason
  const label = segment.action === 'cut' ? 'cut' : segment.action === 'speed' ? segment.speed + '×' : 'keep'
  return reason && reason !== 'manual' && reason !== 'raw' ? label + (segment.action === 'cut' ? ': ' : ' ') + reason : label
}
