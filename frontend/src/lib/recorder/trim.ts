import type { AutoTrimCategoryId, AutoTrimOptions, AutoTrimRule, CutSegment, DetectedCategory, TrimPreset } from './types'

export const presets = ['punchy', 'balanced', 'demo', 'tutorial', 'tight', 'gentle', 'raw'] as const
export const speeds = [1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]
export type TrimRules = Record<AutoTrimCategoryId, AutoTrimRule> & { useVisualStatic: boolean }

export function takeCategories(detected: DetectedCategory[] | undefined, duration: number): DetectedCategory[] {
  const present = detected?.filter(cat => cat.spanCount > 0 && cat.totalMs > 0)
  if (present?.length) return present
  return [{
    id: 'activity', label: 'General Activity', spanCount: duration > 0 ? 1 : 0,
    totalMs: duration, defaultAction: 'keep', defaultSpeed: 2,
  }]
}

export function formatDuration(ms: number) {
  if (ms > 0 && ms < 1000) return '<1s'
  const seconds = Math.round(ms / 1000)
  return (seconds >= 60 ? Math.floor(seconds / 60) + 'm ' : '') + seconds % 60 + 's'
}

// Mirror resolveAutoTrimRules. Go inherits the remaining thresholds and buffers
// from the base preset, even after a custom edit.
export function presetRules(preset: TrimPreset, visual = true): TrimRules {
  const [typing, thinking, agent, pause, tools = agent] = {
    punchy: [0, 0, 3, 1500], balanced: [3, 5, 2.5, 2000], demo: [3, 6, 3, 1500, 2],
    tutorial: [2, 4, 2, 2500], tight: [6, 8, 4, 1200], gentle: [2.5, 4, 1.5, 4000], raw: [1, 1, 1, 2000],
  }[preset]
  const rate = (speed: number, fallback: number): AutoTrimRule => ({
    action: speed === 1 ? 'keep' : speed ? 'speed' : 'cut',
    speed: speed > 1 ? speed : fallback,
  })
  const action = preset === 'raw' ? 'keep' : 'cut'
  return {
    typing: { ...rate(typing, 3), scope: 'all', endBufferMs: 250 },
    ai_thinking: { ...rate(thinking, 5), endBufferMs: preset === 'punchy' ? 200 : 0 },
    agent_browsing: rate(agent, 2.5),
    agent_tools: rate(tools, 2.5),
    idle: { action, speed: 4, minMs: pause },
    unfocused: { action, speed: 6 },
    browsing: { action: 'keep', speed: 2 },
    activity: { action: 'keep', speed: 2 },
    useVisualStatic: visual,
  }
}

export function trimOptions(preset: TrimPreset, rules: TrimRules, present: DetectedCategory[]): AutoTrimOptions {
  const categories: NonNullable<AutoTrimOptions['categories']> = {}
  for (const cat of present) {
    const { action, speed, endBufferMs, ...rest } = rules[cat.id]
    const rule: AutoTrimRule = { ...rest, action }
    if (action === 'speed') rule.speed = speed
    if (action === 'cut' && endBufferMs !== undefined) rule.endBufferMs = endBufferMs
    if (cat.id === 'typing' && !(cat.hasChatScope && cat.hasWorkScope)) rule.scope = 'all'
    categories[cat.id] = rule
  }
  return { preset, categories, useVisualStatic: rules.useVisualStatic }
}

const labels: Record<AutoTrimCategoryId, string> = {
  typing: 'Typing', ai_thinking: 'AI Thinking', agent_browsing: 'Agent Browsing', agent_tools: 'AI Tools',
  unfocused: 'Away', idle: 'Static', browsing: 'Manual Browsing', activity: 'Activity',
}

export function segmentLabel(segment: CutSegment) {
  const { reason, action, speed } = segment
  const label = reason && reason !== 'manual' && reason !== 'raw'
    ? labels[reason as AutoTrimCategoryId] ?? reason.replaceAll('_', ' ') : ''
  if (action === 'cut') return label ? 'cut: ' + (label.includes(' ') ? label : label.toLowerCase()) : 'cut'
  if (action === 'speed') return label ? speed + '× ' + label : speed + '×'
  return label || 'keep'
}
