import fs from 'node:fs'
import path from 'node:path'
import { spawnSync } from 'node:child_process'

export const ALLOWED_OPEN_VIEWS = new Set([
  'html-design',
  'citations',
  'browser',
  'browser-extensions',
  'appearance',
  'plugins',
  'mcp',
  'skills',
  'recorder',
  'voice-usage',
  'dhivehi-dictionary',
  'panels',
])

export const ALLOWED_TRIM_PRESETS = new Set([
  'punchy',
  'balanced',
  'demo',
  'tutorial',
  'tight',
  'gentle',
  'raw',
])

export const ALLOWED_POST_ACTION_TYPES = new Set([
  'openPresenterView',
  'openPanel',
  'openFile',
  'clickSelector',
  'waitMs',
])

export const ALLOWED_THEMES = new Set(['light', 'dark', 'system'])

export const ALLOWED_AUTOTRIM_CATEGORIES = new Set([
  'typing',
  'ai_thinking',
  'agent_browsing',
  'agent_tools',
  'unfocused',
  'idle',
  'browsing',
  'activity',
])

export const ALLOWED_AUTOTRIM_ACTIONS = new Set(['keep', 'speed', 'cut'])
export const ALLOWED_TYPING_SCOPES = new Set(['all', 'chat', 'workspace'])

export const DEFAULT_SHOWCASE_CONFIG = Object.freeze({
  enabled: true,
  holdMs: 2600,
  scrollStepMs: 1400,
  excludeKinds: Object.freeze(['browser', 'reading-trail', 'web']),
  order: Object.freeze(['document', 'html-design', 'spreadsheet', 'presentation', 'design', 'canvas']),
})

export function resolveShowcaseConfig(demoShowcase, defaultShowcase) {
  const base = {
    enabled: DEFAULT_SHOWCASE_CONFIG.enabled,
    holdMs: DEFAULT_SHOWCASE_CONFIG.holdMs,
    scrollStepMs: DEFAULT_SHOWCASE_CONFIG.scrollStepMs,
    excludeKinds: [...DEFAULT_SHOWCASE_CONFIG.excludeKinds],
    order: [...DEFAULT_SHOWCASE_CONFIG.order],
  }
  for (const layer of [defaultShowcase, demoShowcase]) {
    if (layer === undefined || layer === null) continue
    if (typeof layer === 'boolean') {
      base.enabled = layer
      continue
    }
    if (typeof layer !== 'object' || Array.isArray(layer)) continue
    if (typeof layer.enabled === 'boolean') base.enabled = layer.enabled
    if (Number.isFinite(layer.holdMs)) base.holdMs = Math.round(layer.holdMs)
    if (Number.isFinite(layer.scrollStepMs)) base.scrollStepMs = Math.round(layer.scrollStepMs)
    if (Array.isArray(layer.excludeKinds)) {
      base.excludeKinds = layer.excludeKinds.map(k => String(k).trim().toLowerCase()).filter(Boolean)
    }
    if (Array.isArray(layer.order) && layer.order.length > 0) {
      base.order = layer.order.map(k => String(k).trim().toLowerCase()).filter(Boolean)
    }
  }
  return base
}

export function formatShowcaseConfig(cfg) {
  const resolved = resolveShowcaseConfig(cfg, null)
  if (!resolved.enabled) return 'disabled'
  return `enabled (hold=${resolved.holdMs}ms, scroll=${resolved.scrollStepMs}ms, order=${resolved.order.join('>')})`
}

export function parseWindowArg(raw) {
  const value = String(raw ?? '').trim()
  if (!value) {
    throw new Error('Missing value for --window (expected WxH like 1920x1080 or "maximize")')
  }
  if (/^(maximize|max|full)$/i.test(value)) {
    return { maximize: true }
  }
  const match = /^(\d+)[xX](\d+)$/.exec(value)
  if (!match) {
    throw new Error(`Invalid --window "${raw}". Expected WxH (e.g. 1920x1080) or "maximize"`)
  }
  const width = Number(match[1])
  const height = Number(match[2])
  if (width < 640 || width > 7680 || height < 480 || height > 4320) {
    throw new Error(`Invalid --window "${raw}": width must be 640..7680 and height must be 480..4320`)
  }
  return { maximize: false, width, height }
}

export function resolveWindowConfig(overrideWindow, demoWindow, defaultWindow) {
  const chosen = overrideWindow ?? demoWindow ?? defaultWindow ?? { maximize: true }
  if (chosen && typeof chosen === 'object') {
    if (chosen.maximize === true) {
      return { maximize: true }
    }
    if (Number.isFinite(chosen.width) && Number.isFinite(chosen.height)) {
      return {
        maximize: false,
        width: Math.round(chosen.width),
        height: Math.round(chosen.height),
      }
    }
  }
  return { maximize: true }
}

export function formatWindowConfig(win) {
  if (!win || win.maximize) return 'maximize (full usable screen)'
  return `${win.width}x${win.height}`
}

export const UI_FIELD_BOUNDS = Object.freeze({
  chatWidth: { key: 'chat-width', min: 300, max: 2560, integer: true },
  uiFontSize: { key: 'ui-font-size', min: 11, max: 18, integer: false },
  uiIconSize: { key: 'ui-icon-size', min: 12, max: 22, integer: true },
  toolsWidth: { key: 'tools-width', min: 276, max: 480, integer: true },
  filesWidth: { key: 'files-width', min: 200, max: 480, integer: true },
})

export function resolveUiConfig(demoUi, defaultUi) {
  const merged = {
    ...(defaultUi && typeof defaultUi === 'object' && !Array.isArray(defaultUi) ? defaultUi : {}),
    ...(demoUi && typeof demoUi === 'object' && !Array.isArray(demoUi) ? demoUi : {}),
  }
  const out = {}
  for (const [field, spec] of Object.entries(UI_FIELD_BOUNDS)) {
    const raw = merged[field]
    if (raw === undefined || raw === null) continue
    const num = Number(raw)
    if (!Number.isFinite(num)) continue
    out[field] = spec.integer ? Math.round(num) : num
  }
  return out
}

export function formatUiConfig(ui) {
  if (!ui || typeof ui !== 'object') return 'default'
  const parts = []
  if (ui.chatWidth !== undefined) parts.push(`chatWidth=${ui.chatWidth}px`)
  if (ui.uiFontSize !== undefined) parts.push(`uiFontSize=${ui.uiFontSize}px`)
  if (ui.uiIconSize !== undefined) parts.push(`uiIconSize=${ui.uiIconSize}px`)
  if (ui.toolsWidth !== undefined) parts.push(`toolsWidth=${ui.toolsWidth}px`)
  if (ui.filesWidth !== undefined) parts.push(`filesWidth=${ui.filesWidth}px`)
  return parts.length > 0 ? parts.join(', ') : 'default'
}

export const DEFAULT_DEMO_DEFAULTS = Object.freeze({
  harness: 'codex',
  model: 'gpt-6.2-sol',
  preset: 'demo',
  theme: 'light',
  accent: 'emerald',
  timeoutMs: 0,
  typingDelayMs: 20,
  window: Object.freeze({ maximize: true }),
  ui: Object.freeze({ chatWidth: 520, uiFontSize: 15.5, uiIconSize: 17 }),
  showcase: DEFAULT_SHOWCASE_CONFIG,
})

export function parseCliArgs(argv) {
  const opts = {
    manifest: null,
    prompt: null,
    prompts: null,
    out: null,
    poster: null,
    outDir: null,
    project: null,
    list: false,
    dryRun: false,
    only: [],
    skip: [],
    harness: null,
    model: null,
    preset: null,
    timeoutMs: 0,
    timeoutExplicit: false,
    window: null,
    keyframes: null,
    keepTmp: false,
    background: true,
    syncHtml: true,
    help: false,
  }

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]
    const nextValue = ({ allowDash = false } = {}) => {
      if (i + 1 >= argv.length || (!allowDash && argv[i + 1].startsWith('--'))) {
        throw new Error(`Missing value for flag ${arg}`)
      }
      i += 1
      return argv[i]
    }

    if (arg === '--help' || arg === '-h') {
      opts.help = true
    } else if (arg === '--list') {
      opts.list = true
    } else if (arg === '--dry-run') {
      opts.dryRun = true
    } else if (arg === '--keep-tmp') {
      opts.keepTmp = true
    } else if (arg === '--focus') {
      opts.background = false
    } else if (arg === '--background') {
      opts.background = true
    } else if (arg === '--no-sync-html') {
      opts.syncHtml = false
    } else if (arg === '--sync-html') {
      opts.syncHtml = true
    } else if (arg === '--manifest') {
      opts.manifest = nextValue()
    } else if (arg.startsWith('--manifest=')) {
      opts.manifest = arg.slice('--manifest='.length)
    } else if (arg === '--prompt') {
      opts.prompt = nextValue({ allowDash: true })
    } else if (arg.startsWith('--prompt=')) {
      opts.prompt = arg.slice('--prompt='.length)
    } else if (arg === '--prompts') {
      opts.prompts = nextValue()
    } else if (arg.startsWith('--prompts=')) {
      opts.prompts = arg.slice('--prompts='.length)
    } else if (arg === '--out') {
      opts.out = nextValue()
    } else if (arg.startsWith('--out=')) {
      opts.out = arg.slice('--out='.length)
    } else if (arg === '--poster') {
      opts.poster = nextValue()
    } else if (arg.startsWith('--poster=')) {
      opts.poster = arg.slice('--poster='.length)
    } else if (arg === '--out-dir') {
      opts.outDir = nextValue()
    } else if (arg.startsWith('--out-dir=')) {
      opts.outDir = arg.slice('--out-dir='.length)
    } else if (arg === '--project') {
      opts.project = nextValue({ allowDash: true })
    } else if (arg.startsWith('--project=')) {
      opts.project = arg.slice('--project='.length)
    } else if (arg === '--only') {
      opts.only.push(...splitCsv(nextValue()))
    } else if (arg.startsWith('--only=')) {
      opts.only.push(...splitCsv(arg.slice('--only='.length)))
    } else if (arg === '--skip') {
      opts.skip.push(...splitCsv(nextValue()))
    } else if (arg.startsWith('--skip=')) {
      opts.skip.push(...splitCsv(arg.slice('--skip='.length)))
    } else if (arg === '--harness') {
      opts.harness = nextValue()
    } else if (arg.startsWith('--harness=')) {
      opts.harness = arg.slice('--harness='.length)
    } else if (arg === '--model') {
      opts.model = nextValue()
    } else if (arg.startsWith('--model=')) {
      opts.model = arg.slice('--model='.length)
    } else if (arg === '--preset') {
      opts.preset = nextValue()
    } else if (arg.startsWith('--preset=')) {
      opts.preset = arg.slice('--preset='.length)
    } else if (arg === '--timeout') {
      opts.timeoutMs = parseTimeoutArg(nextValue())
      opts.timeoutExplicit = true
    } else if (arg.startsWith('--timeout=')) {
      opts.timeoutMs = parseTimeoutArg(arg.slice('--timeout='.length))
      opts.timeoutExplicit = true
    } else if (arg === '--window') {
      opts.window = parseWindowArg(nextValue())
    } else if (arg.startsWith('--window=')) {
      opts.window = parseWindowArg(arg.slice('--window='.length))
    } else if (arg === '--keyframes') {
      opts.keyframes = nextValue()
    } else if (arg.startsWith('--keyframes=')) {
      opts.keyframes = arg.slice('--keyframes='.length)
    } else {
      throw new Error(`Unknown argument: ${arg}`)
    }
  }

  if (opts.preset && !ALLOWED_TRIM_PRESETS.has(opts.preset)) {
    throw new Error(
      `Invalid --preset "${opts.preset}". Allowed: ${[...ALLOWED_TRIM_PRESETS].join(', ')}`,
    )
  }

  const inputModes = [
    opts.manifest ? '--manifest' : null,
    opts.prompt !== null ? '--prompt' : null,
    opts.prompts ? '--prompts' : null,
  ].filter(Boolean)
  if (inputModes.length > 1) {
    throw new Error(`Cannot combine ${inputModes.join(' and ')}; choose one input source`)
  }
  if (opts.prompt !== null && !String(opts.prompt).trim()) {
    throw new Error('Value for --prompt must be a non-empty string')
  }

  return opts
}

function parseTimeoutArg(raw) {
  const str = String(raw ?? '').trim()
  if (!str) {
    throw new Error('Missing value for --timeout. Expected 0 (unlimited) or milliseconds >= 1000')
  }
  const n = Number(str)
  if (!Number.isFinite(n) || (n !== 0 && n < 1000)) {
    throw new Error(`Invalid --timeout "${raw}". Expected 0 (unlimited) or milliseconds >= 1000`)
  }
  return Math.round(n)
}

export function resolveTimeoutMs(
  overrideTimeoutMs,
  demoTimeoutMs,
  defaultTimeoutMs,
  { overrideExplicit = false } = {},
) {
  if (overrideExplicit) {
    return Number.isFinite(overrideTimeoutMs) && overrideTimeoutMs > 0 ? Math.round(overrideTimeoutMs) : 0
  }
  if (Number.isFinite(overrideTimeoutMs) && overrideTimeoutMs > 0) {
    return Math.round(overrideTimeoutMs)
  }
  if (demoTimeoutMs !== undefined && demoTimeoutMs !== null && Number.isFinite(Number(demoTimeoutMs))) {
    const val = Math.round(Number(demoTimeoutMs))
    return val > 0 ? val : 0
  }
  if (defaultTimeoutMs !== undefined && defaultTimeoutMs !== null && Number.isFinite(Number(defaultTimeoutMs))) {
    const val = Math.round(Number(defaultTimeoutMs))
    return val > 0 ? val : 0
  }
  return 0
}

export function formatTimeoutMs(timeoutMs) {
  const n = Number(timeoutMs)
  if (!Number.isFinite(n) || n <= 0) return 'unlimited'
  return `${Math.round(n)}ms`
}

function splitCsv(raw) {
  return String(raw)
    .split(',')
    .map(part => part.trim())
    .filter(Boolean)
}

export function normalizePrompts(scenario) {
  if (Array.isArray(scenario.prompts) && scenario.prompts.length > 0) {
    return scenario.prompts.map(p => String(p).trim()).filter(Boolean)
  }
  if (typeof scenario.prompt === 'string' && scenario.prompt.trim()) {
    return [scenario.prompt.trim()]
  }
  return []
}

export function validateManifest(manifest) {
  const errors = []
  if (!manifest || typeof manifest !== 'object' || Array.isArray(manifest)) {
    return { valid: false, errors: ['Manifest root must be a JSON object'] }
  }

  if (manifest.schemaVersion !== 1) {
    errors.push(`manifest.schemaVersion must be 1 (got ${JSON.stringify(manifest.schemaVersion)})`)
  }

  const defaults = manifest.defaults ?? {}
  if (typeof defaults !== 'object' || Array.isArray(defaults)) {
    errors.push('manifest.defaults must be an object when present')
  } else {
    if (defaults.preset !== undefined && !ALLOWED_TRIM_PRESETS.has(defaults.preset)) {
      errors.push(`manifest.defaults.preset "${defaults.preset}" is invalid`)
    }
    if (defaults.theme !== undefined && !ALLOWED_THEMES.has(defaults.theme)) {
      errors.push(`manifest.defaults.theme "${defaults.theme}" must be light, dark, or system`)
    }
    if (
      defaults.timeoutMs !== undefined &&
      (!Number.isFinite(defaults.timeoutMs) || (defaults.timeoutMs !== 0 && defaults.timeoutMs < 1000))
    ) {
      errors.push('manifest.defaults.timeoutMs must be 0 (unlimited) or a number >= 1000')
    }
    if (
      defaults.typingDelayMs !== undefined &&
      (!Number.isFinite(defaults.typingDelayMs) || defaults.typingDelayMs < 1 || defaults.typingDelayMs > 500)
    ) {
      errors.push('manifest.defaults.typingDelayMs must be between 1 and 500')
    }
    if (defaults.window !== undefined) {
      validateWindowConfig(defaults.window, 'manifest.defaults.window', errors)
    }
    if (defaults.ui !== undefined) {
      validateUiConfig(defaults.ui, 'manifest.defaults.ui', errors)
    }
    if (defaults.showcase !== undefined) {
      validateShowcaseConfig(defaults.showcase, 'manifest.defaults.showcase', errors)
    }
    if (defaults.autoTrimOverrides !== undefined) {
      validateAutoTrimOverrides(defaults.autoTrimOverrides, 'manifest.defaults.autoTrimOverrides', errors)
    }
  }

  if (!Array.isArray(manifest.demos) || manifest.demos.length === 0) {
    errors.push('manifest.demos must be a non-empty array')
    return { valid: false, errors }
  }

  const seenIds = new Set()
  const seenVideos = new Set()

  manifest.demos.forEach((demo, idx) => {
    const label = `demos[${idx}]`
    if (!demo || typeof demo !== 'object' || Array.isArray(demo)) {
      errors.push(`${label} must be an object`)
      return
    }

    if (typeof demo.id !== 'string' || !/^[a-z0-9][a-z0-9-]*$/.test(demo.id)) {
      errors.push(`${label}.id must be a non-empty kebab-case slug`)
    } else if (seenIds.has(demo.id)) {
      errors.push(`${label}.id "${demo.id}" is duplicated`)
    } else {
      seenIds.add(demo.id)
    }

    const prefix = demo.id ? `demo "${demo.id}"` : label

    if (typeof demo.title !== 'string' || !demo.title.trim()) {
      errors.push(`${prefix}: title must be a non-empty string`)
    }

    if (typeof demo.outVideo !== 'string' || !demo.outVideo.endsWith('.mp4')) {
      errors.push(`${prefix}: outVideo must be a .mp4 path`)
    } else if (seenVideos.has(demo.outVideo)) {
      errors.push(`${prefix}: outVideo "${demo.outVideo}" is duplicated`)
    } else {
      seenVideos.add(demo.outVideo)
    }

    if (typeof demo.outPoster !== 'string' || !demo.outPoster.endsWith('.png')) {
      errors.push(`${prefix}: outPoster must be a .png path`)
    }

    const prompts = normalizePrompts(demo)
    if (prompts.length === 0) {
      errors.push(`${prefix}: must define a non-empty "prompt" string or "prompts" array`)
    }
    if (demo.prompt !== undefined && demo.prompts !== undefined) {
      errors.push(`${prefix}: define either "prompt" or "prompts", not both`)
    }

    if (demo.preset !== undefined && !ALLOWED_TRIM_PRESETS.has(demo.preset)) {
      errors.push(`${prefix}: invalid trim preset "${demo.preset}"`)
    }

    if (
      demo.timeoutMs !== undefined &&
      (!Number.isFinite(demo.timeoutMs) || (demo.timeoutMs !== 0 && demo.timeoutMs < 1000))
    ) {
      errors.push(`${prefix}: timeoutMs must be 0 (unlimited) or >= 1000`)
    }

    if (demo.window !== undefined) {
      validateWindowConfig(demo.window, `${prefix}: window`, errors)
    }

    if (demo.ui !== undefined) {
      validateUiConfig(demo.ui, `${prefix}: ui`, errors)
    }

    if (demo.showcase !== undefined) {
      validateShowcaseConfig(demo.showcase, `${prefix}: showcase`, errors)
    }

    if (demo.autoTrimOverrides !== undefined) {
      validateAutoTrimOverrides(demo.autoTrimOverrides, `${prefix}: autoTrimOverrides`, errors)
    }

    if (demo.setup !== undefined) {
      validateSetup(demo.setup, prefix, errors)
    }

    if (demo.postActions !== undefined) {
      validatePostActions(demo.postActions, prefix, errors)
    }
  })

  return { valid: errors.length === 0, errors }
}

function validateWindowConfig(win, label, errors) {
  if (!win || typeof win !== 'object' || Array.isArray(win)) {
    errors.push(`${label} must be an object`)
    return
  }
  if (win.maximize !== undefined && typeof win.maximize !== 'boolean') {
    errors.push(`${label}.maximize must be a boolean`)
  }
  const hasWidth = win.width !== undefined
  const hasHeight = win.height !== undefined
  if (hasWidth !== hasHeight) {
    errors.push(`${label} must specify both width and height together`)
  }
  if (hasWidth && (!Number.isInteger(win.width) || win.width < 640 || win.width > 7680)) {
    errors.push(`${label}.width must be an integer between 640 and 7680`)
  }
  if (hasHeight && (!Number.isInteger(win.height) || win.height < 480 || win.height > 4320)) {
    errors.push(`${label}.height must be an integer between 480 and 4320`)
  }
  if (win.maximize !== true && !(hasWidth && hasHeight)) {
    errors.push(`${label} must set maximize: true or specify both width and height`)
  }
}

function validateUiConfig(ui, label, errors) {
  if (!ui || typeof ui !== 'object' || Array.isArray(ui)) {
    errors.push(`${label} must be an object`)
    return
  }
  for (const [field, value] of Object.entries(ui)) {
    const spec = UI_FIELD_BOUNDS[field]
    if (!spec) {
      errors.push(
        `${label}.${field} is not supported (allowed: ${Object.keys(UI_FIELD_BOUNDS).join(', ')})`,
      )
      continue
    }
    if (typeof value !== 'number' || !Number.isFinite(value) || value < spec.min || value > spec.max) {
      errors.push(`${label}.${field} must be a number between ${spec.min} and ${spec.max}`)
    }
  }
}

const ALLOWED_SHOWCASE_KEYS = new Set(['enabled', 'holdMs', 'scrollStepMs', 'excludeKinds', 'order'])

function validateShowcaseConfig(cfg, label, errors) {
  if (!cfg || typeof cfg !== 'object' || Array.isArray(cfg)) {
    errors.push(`${label} must be an object`)
    return
  }
  for (const key of Object.keys(cfg)) {
    if (!ALLOWED_SHOWCASE_KEYS.has(key)) {
      errors.push(`${label}.${key} is not supported (allowed: ${[...ALLOWED_SHOWCASE_KEYS].join(', ')})`)
    }
  }
  if (cfg.enabled !== undefined && typeof cfg.enabled !== 'boolean') {
    errors.push(`${label}.enabled must be a boolean`)
  }
  if (
    cfg.holdMs !== undefined &&
    (typeof cfg.holdMs !== 'number' || !Number.isFinite(cfg.holdMs) || cfg.holdMs < 200 || cfg.holdMs > 30000)
  ) {
    errors.push(`${label}.holdMs must be a number between 200 and 30000`)
  }
  if (
    cfg.scrollStepMs !== undefined &&
    (typeof cfg.scrollStepMs !== 'number' ||
      !Number.isFinite(cfg.scrollStepMs) ||
      cfg.scrollStepMs < 200 ||
      cfg.scrollStepMs > 15000)
  ) {
    errors.push(`${label}.scrollStepMs must be a number between 200 and 15000`)
  }
  if (cfg.excludeKinds !== undefined) {
    if (!Array.isArray(cfg.excludeKinds)) {
      errors.push(`${label}.excludeKinds must be an array of non-empty strings`)
    } else {
      for (let i = 0; i < cfg.excludeKinds.length; i++) {
        if (typeof cfg.excludeKinds[i] !== 'string' || !cfg.excludeKinds[i].trim()) {
          errors.push(`${label}.excludeKinds[${i}] must be a non-empty string`)
        }
      }
    }
  }
  if (cfg.order !== undefined) {
    if (!Array.isArray(cfg.order) || cfg.order.length === 0) {
      errors.push(`${label}.order must be a non-empty array of non-empty strings`)
    } else {
      for (let i = 0; i < cfg.order.length; i++) {
        if (typeof cfg.order[i] !== 'string' || !cfg.order[i].trim()) {
          errors.push(`${label}.order[${i}] must be a non-empty string`)
        }
      }
    }
  }
}

const ALLOWED_AUTOTRIM_RULE_KEYS = new Set(['action', 'speed', 'minMs', 'bufferMs', 'endBufferMs', 'scope'])

function validateAutoTrimOverrides(overrides, label, errors) {
  if (!overrides || typeof overrides !== 'object' || Array.isArray(overrides)) {
    errors.push(`${label} must be an object`)
    return
  }
  for (const [category, rule] of Object.entries(overrides)) {
    if (!ALLOWED_AUTOTRIM_CATEGORIES.has(category)) {
      errors.push(
        `${label}.${category} is not a supported category (allowed: ${[...ALLOWED_AUTOTRIM_CATEGORIES].join(', ')})`,
      )
      continue
    }
    if (!rule || typeof rule !== 'object' || Array.isArray(rule)) {
      errors.push(`${label}.${category} must be an object`)
      continue
    }
    for (const key of Object.keys(rule)) {
      if (!ALLOWED_AUTOTRIM_RULE_KEYS.has(key)) {
        errors.push(`${label}.${category}.${key} is not supported`)
      }
    }
    if (rule.action !== undefined && !ALLOWED_AUTOTRIM_ACTIONS.has(rule.action)) {
      errors.push(`${label}.${category}.action "${rule.action}" must be keep, speed, or cut`)
    }
    if (
      rule.speed !== undefined &&
      (typeof rule.speed !== 'number' || !Number.isFinite(rule.speed) || rule.speed < 1.0 || rule.speed > 12.0)
    ) {
      errors.push(`${label}.${category}.speed must be a number between 1.0 and 12.0`)
    }
    for (const msKey of ['minMs', 'bufferMs', 'endBufferMs']) {
      if (
        rule[msKey] !== undefined &&
        (typeof rule[msKey] !== 'number' || !Number.isFinite(rule[msKey]) || rule[msKey] < 0)
      ) {
        errors.push(`${label}.${category}.${msKey} must be a non-negative number`)
      }
    }
    if (rule.scope !== undefined && !ALLOWED_TYPING_SCOPES.has(rule.scope)) {
      errors.push(`${label}.${category}.scope "${rule.scope}" must be all, chat, or workspace`)
    }
  }
}

function validateSetup(setup, prefix, errors) {
  if (!setup || typeof setup !== 'object' || Array.isArray(setup)) {
    errors.push(`${prefix}: setup must be an object`)
    return
  }

  if (setup.project !== undefined && (typeof setup.project !== 'string' || !setup.project.trim())) {
    errors.push(`${prefix}: setup.project must be a non-empty string`)
  }

  if (setup.theme !== undefined && !ALLOWED_THEMES.has(setup.theme)) {
    errors.push(`${prefix}: setup.theme "${setup.theme}" must be light, dark, or system`)
  }

  if (setup.accent !== undefined && (typeof setup.accent !== 'string' || !setup.accent.trim())) {
    errors.push(`${prefix}: setup.accent must be a non-empty string`)
  }

  if (setup.openFile !== undefined && setup.openFile !== null) {
    if (typeof setup.openFile !== 'string' || !setup.openFile.trim()) {
      errors.push(`${prefix}: setup.openFile must be a non-empty string when provided`)
    }
  }

  if (setup.subagentsEnabled !== undefined && typeof setup.subagentsEnabled !== 'boolean') {
    errors.push(`${prefix}: setup.subagentsEnabled must be a boolean`)
  }

  if (setup.openView !== undefined && setup.openView !== null) {
    if (typeof setup.openView !== 'string' || !ALLOWED_OPEN_VIEWS.has(setup.openView)) {
      errors.push(
        `${prefix}: setup.openView "${setup.openView}" is not supported (allowed: ${[...ALLOWED_OPEN_VIEWS].join(', ')})`,
      )
    }
  }

  if (setup.plugins !== undefined) {
    if (Array.isArray(setup.plugins)) {
      for (const p of setup.plugins) {
        if (typeof p !== 'string' || !p.trim()) {
          errors.push(`${prefix}: setup.plugins entries must be non-empty strings`)
        }
      }
    } else if (setup.plugins && typeof setup.plugins === 'object') {
      for (const key of ['enable', 'disable']) {
        if (setup.plugins[key] !== undefined) {
          if (!Array.isArray(setup.plugins[key])) {
            errors.push(`${prefix}: setup.plugins.${key} must be an array`)
          } else {
            for (const p of setup.plugins[key]) {
              if (typeof p !== 'string' || !p.trim()) {
                errors.push(`${prefix}: setup.plugins.${key} entries must be non-empty strings`)
              }
            }
          }
        }
      }
    } else {
      errors.push(`${prefix}: setup.plugins must be an array or { enable?, disable? } object`)
    }
  }

  if (setup.seedFiles !== undefined) {
    if (!Array.isArray(setup.seedFiles)) {
      errors.push(`${prefix}: setup.seedFiles must be an array`)
    } else {
      const seenPaths = new Set()
      for (let i = 0; i < setup.seedFiles.length; i++) {
        const file = setup.seedFiles[i]
        if (!file || typeof file !== 'object') {
          errors.push(`${prefix}: setup.seedFiles[${i}] must be an object`)
          continue
        }
        if (typeof file.path !== 'string' || !file.path.trim()) {
          errors.push(`${prefix}: setup.seedFiles[${i}].path must be a non-empty string`)
        } else if (path.isAbsolute(file.path) || file.path.split(/[\\/]/).includes('..')) {
          errors.push(`${prefix}: setup.seedFiles[${i}].path "${file.path}" must be a safe relative path`)
        } else if (seenPaths.has(file.path)) {
          errors.push(`${prefix}: setup.seedFiles[${i}].path "${file.path}" is duplicated`)
        } else {
          seenPaths.add(file.path)
        }
        if (typeof file.content !== 'string') {
          errors.push(`${prefix}: setup.seedFiles[${i}].content must be a string`)
        }
        if (file.trust !== undefined && typeof file.trust !== 'boolean') {
          errors.push(`${prefix}: setup.seedFiles[${i}].trust must be a boolean`)
        }
      }
    }
  }
}

function validatePostActions(actions, prefix, errors) {
  if (!Array.isArray(actions)) {
    errors.push(`${prefix}: postActions must be an array`)
    return
  }
  actions.forEach((act, i) => {
    if (!act || typeof act !== 'object' || Array.isArray(act)) {
      errors.push(`${prefix}: postActions[${i}] must be an object`)
      return
    }
    if (!ALLOWED_POST_ACTION_TYPES.has(act.type)) {
      errors.push(
        `${prefix}: postActions[${i}].type "${act.type}" is invalid (allowed: ${[...ALLOWED_POST_ACTION_TYPES].join(', ')})`,
      )
      return
    }
    if (act.type === 'openPanel' && (!act.panel || !ALLOWED_OPEN_VIEWS.has(act.panel))) {
      errors.push(`${prefix}: postActions[${i}].panel "${act.panel}" is invalid`)
    }
    if (act.type === 'waitMs' && (!Number.isFinite(act.ms) || act.ms < 0)) {
      errors.push(`${prefix}: postActions[${i}].ms must be a non-negative number`)
    }
    if (act.type === 'clickSelector' && (typeof act.selector !== 'string' || !act.selector.trim())) {
      errors.push(`${prefix}: postActions[${i}].selector must be a non-empty string`)
    }
    if (act.type === 'openFile' && (typeof act.path !== 'string' || !act.path.trim())) {
      errors.push(`${prefix}: postActions[${i}].path must be a non-empty string`)
    }
  })
}

export function filterDemos(demos, { only = [], skip = [] } = {}) {
  const byId = new Map(demos.map(d => [d.id, d]))
  const unknownOnly = only.filter(id => !byId.has(id))
  if (unknownOnly.length > 0) {
    throw new Error(`Unknown demo ID(s) in --only: ${unknownOnly.join(', ')}`)
  }
  const unknownSkip = skip.filter(id => !byId.has(id))
  if (unknownSkip.length > 0) {
    throw new Error(`Unknown demo ID(s) in --skip: ${unknownSkip.join(', ')}`)
  }
  const onlySet = only.length > 0 ? new Set(only) : null
  const skipSet = new Set(skip)
  return demos.filter(d => (!onlySet || onlySet.has(d.id)) && !skipSet.has(d.id))
}

export function loadManifest(manifestPath) {
  const absPath = path.resolve(manifestPath)
  const raw = fs.readFileSync(absPath, 'utf8')
  let parsed
  try {
    parsed = JSON.parse(raw)
  } catch (err) {
    throw new Error(`Failed to parse manifest JSON at ${absPath}: ${err.message}`)
  }
  const result = validateManifest(parsed)
  if (!result.valid) {
    throw new Error(`Invalid manifest (${absPath}):\n  - ${result.errors.join('\n  - ')}`)
  }
  return { absPath, manifest: parsed }
}

export function slugifyId(raw, fallback = 'demo') {
  const clean = String(raw ?? '')
    .toLowerCase()
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
    .replace(/-+$/g, '')
  return clean && /^[a-z0-9]/.test(clean) ? clean : fallback
}

export function derivePosterPath(videoPath, explicitPoster = null) {
  if (explicitPoster && String(explicitPoster).trim()) {
    return String(explicitPoster).trim()
  }
  const raw = String(videoPath ?? '').trim()
  if (/\.mp4$/i.test(raw)) {
    return raw.replace(/\.mp4$/i, '.png')
  }
  return `${raw}.png`
}

function makeAdHocDefaults() {
  return {
    harness: DEFAULT_DEMO_DEFAULTS.harness,
    model: DEFAULT_DEMO_DEFAULTS.model,
    preset: DEFAULT_DEMO_DEFAULTS.preset,
    theme: DEFAULT_DEMO_DEFAULTS.theme,
    accent: DEFAULT_DEMO_DEFAULTS.accent,
    timeoutMs: 0,
    typingDelayMs: DEFAULT_DEMO_DEFAULTS.typingDelayMs,
    window: { maximize: true },
    ui: { ...DEFAULT_DEMO_DEFAULTS.ui },
    showcase: resolveShowcaseConfig(null, null),
  }
}

export function buildAdHocManifest({
  prompt,
  out = null,
  poster = null,
  outDir = null,
  project = null,
} = {}) {
  const trimmedPrompt = String(prompt ?? '').trim()
  if (!trimmedPrompt) {
    throw new Error('--prompt must be a non-empty string')
  }

  let outVideo = out ? String(out).trim() : null
  let baseSlug = ''
  if (outVideo) {
    if (!outVideo.endsWith('.mp4')) {
      throw new Error(`--out "${outVideo}" must end with .mp4`)
    }
    baseSlug = slugifyId(path.basename(outVideo, path.extname(outVideo)), 'demo')
  } else {
    const words = trimmedPrompt.split(/\s+/).slice(0, 5).join(' ')
    baseSlug = slugifyId(project || words, 'demo')
    const dir = outDir ? String(outDir).trim() : 'demos-out'
    outVideo = path.join(dir, `${baseSlug}.mp4`)
  }

  const outPoster = derivePosterPath(outVideo, poster)
  if (!outPoster.endsWith('.png')) {
    throw new Error(`--poster "${outPoster}" must end with .png`)
  }

  const projectName =
    (project && String(project).trim()) ||
    baseSlug
      .split('-')
      .map(w => (w ? w[0].toUpperCase() + w.slice(1) : ''))
      .join(' ')
      .trim() ||
    'Edzet Demo'

  const manifest = {
    schemaVersion: 1,
    defaults: makeAdHocDefaults(),
    demos: [
      {
        id: baseSlug,
        title: projectName,
        outVideo,
        outPoster,
        setup: {
          project: projectName,
          plugins: ['recorder', 'html-design'],
          seedFiles: [],
        },
        prompt: trimmedPrompt,
      },
    ],
  }

  const check = validateManifest(manifest)
  if (!check.valid) {
    throw new Error(`Invalid ad-hoc demo configuration:\n  - ${check.errors.join('\n  - ')}`)
  }
  return manifest
}

function parsePromptBlock(rawBlock, index, usedIds, outDir) {
  const lines = rawBlock.replace(/\r\n/g, '\n').split('\n')
  while (lines.length > 0 && !lines[0].trim()) lines.shift()
  while (lines.length > 0 && !lines[lines.length - 1].trim()) lines.pop()
  if (lines.length === 0) return null

  let idBase = ''
  let projectName = ''
  let title = ''

  const headingMatch = /^#+\s*(.+?)\s*$/.exec(lines[0])
  if (headingMatch && lines.slice(1).some(l => l.trim())) {
    const header = headingMatch[1].trim()
    lines.shift()
    while (lines.length > 0 && !lines[0].trim()) lines.shift()
    const pipeIdx = header.indexOf('|')
    if (pipeIdx !== -1) {
      const left = header.slice(0, pipeIdx).trim()
      const right = header.slice(pipeIdx + 1).trim()
      idBase = slugifyId(left || right, `demo-${index + 1}`)
      projectName = right || left || `Demo ${index + 1}`
      title = projectName
    } else {
      idBase = slugifyId(header, `demo-${index + 1}`)
      projectName = header
      title = header
    }
  } else {
    idBase = `demo-${index + 1}`
    projectName = `Demo ${index + 1}`
    title = `Demo ${index + 1}`
  }

  const promptText = lines.join('\n').trim()
  if (!promptText) return null

  let id = idBase
  let suffix = 2
  while (usedIds.has(id)) {
    id = `${idBase}-${suffix}`
    suffix += 1
  }
  usedIds.add(id)

  const outVideo = path.join(outDir, `${id}.mp4`)
  const outPoster = path.join(outDir, `${id}.png`)

  return {
    id,
    title,
    outVideo,
    outPoster,
    setup: {
      project: projectName,
      plugins: ['recorder', 'html-design'],
      seedFiles: [],
    },
    prompt: promptText,
  }
}

export function parsePromptsFileContent(content, { outDir = 'demos-out' } = {}) {
  const normalized = String(content ?? '').replace(/\r\n/g, '\n')
  const trimmed = normalized.trim()
  if (!trimmed) {
    throw new Error('Prompts file contains no prompts')
  }

  const hasHrSeparator = /^[ \t]*---+[ \t]*$/m.test(normalized)
  const hasHeadingLines = /^#+\s+\S+/m.test(normalized)

  let rawBlocks = []
  if (hasHrSeparator) {
    rawBlocks = normalized.split(/^[ \t]*---+[ \t]*$/m)
  } else if (hasHeadingLines) {
    const lines = normalized.split('\n')
    let current = []
    for (const line of lines) {
      if (/^#+\s+\S+/.test(line) && current.some(l => l.trim())) {
        rawBlocks.push(current.join('\n'))
        current = [line]
      } else {
        current.push(line)
      }
    }
    if (current.some(l => l.trim())) {
      rawBlocks.push(current.join('\n'))
    }
  } else {
    rawBlocks = normalized.split(/\n[ \t]*\n+/)
  }

  const usedIds = new Set()
  const demos = []
  for (const block of rawBlocks) {
    const parsed = parsePromptBlock(block, demos.length, usedIds, outDir)
    if (parsed) demos.push(parsed)
  }

  if (demos.length === 0) {
    throw new Error('Prompts file contains no valid prompt blocks')
  }

  const manifest = {
    schemaVersion: 1,
    defaults: makeAdHocDefaults(),
    demos,
  }
  const check = validateManifest(manifest)
  if (!check.valid) {
    throw new Error(`Invalid prompts file:\n  - ${check.errors.join('\n  - ')}`)
  }
  return manifest
}

export function loadPromptsFile(filePath, { outDir = 'demos-out' } = {}) {
  const absPath = path.resolve(filePath)
  const raw = fs.readFileSync(absPath, 'utf8')
  const manifest = parsePromptsFileContent(raw, { outDir: outDir || 'demos-out' })
  return { absPath, manifest }
}

/**
 * Pure helper that updates ONLY the `<img ... width="..." height="...">` inside
 * `<article id="<articleId>" ...>...</article>`, preserving all other markup byte-for-byte.
 */
export function syncPosterDimensionsInHtml(htmlContent, articleId, width, height) {
  if (typeof htmlContent !== 'string') return htmlContent
  const id = String(articleId ?? '').trim()
  const w = Math.round(Number(width))
  const h = Math.round(Number(height))
  if (!id || !Number.isFinite(w) || w <= 0 || !Number.isFinite(h) || h <= 0) {
    return htmlContent
  }
  const escapedId = id.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const articleRx = new RegExp(
    `(<article\\b[^>]*\\bid=(["'])${escapedId}\\2[^>]*>)([\\s\\S]*?)(<\\/article>)`,
  )
  return htmlContent.replace(articleRx, (fullMatch, openTag, _quote, inner, closeTag) => {
    const imgRx = /<img\b[^>]*>/
    const imgMatch = imgRx.exec(inner)
    if (!imgMatch) return fullMatch
    const origImg = imgMatch[0]
    let nextImg = origImg
    if (/\bwidth=(["'])\d+\1/.test(nextImg)) {
      nextImg = nextImg.replace(/\bwidth=(["'])\d+\1/, `width=$1${w}$1`)
    } else {
      nextImg = nextImg.replace(/^<img\b/, `<img width="${w}"`)
    }
    if (/\bheight=(["'])\d+\1/.test(nextImg)) {
      nextImg = nextImg.replace(/\bheight=(["'])\d+\1/, `height=$1${h}$1`)
    } else if (/\bwidth=(["'])\d+\1/.test(nextImg)) {
      nextImg = nextImg.replace(/(\bwidth=(["'])\d+\2)/, `$1 height="${h}"`)
    } else {
      nextImg = nextImg.replace(/^<img\b/, `<img height="${h}"`)
    }
    if (nextImg === origImg) return fullMatch
    const nextInner =
      inner.slice(0, imgMatch.index) +
      nextImg +
      inner.slice(imgMatch.index + origImg.length)
    return openTag + nextInner + closeTag
  })
}

export function syncPosterDimensionsInFile(htmlPath, articleId, width, height) {
  const absPath = path.resolve(htmlPath)
  const prevHtml = fs.readFileSync(absPath, 'utf8')
  const nextHtml = syncPosterDimensionsInHtml(prevHtml, articleId, width, height)
  if (nextHtml === prevHtml) {
    return { updated: false, path: absPath }
  }
  const tmpPath = `${absPath}.tmp-${process.pid}-${Date.now()}`
  fs.writeFileSync(tmpPath, nextHtml, 'utf8')
  fs.renameSync(tmpPath, absPath)
  return { updated: true, path: absPath }
}

/**
 * Reads exact pixel dimensions from a PNG file's IHDR chunk (zero external tools).
 */
export function readPngDimensions(pngPath) {
  try {
    const fd = fs.openSync(pngPath, 'r')
    try {
      const buf = Buffer.alloc(24)
      const bytesRead = fs.readSync(fd, buf, 0, 24, 0)
      if (bytesRead < 24) return null
      // Verify PNG signature (89 50 4E 47 0D 0A 1A 0A) and IHDR chunk type.
      if (
        buf[0] !== 0x89 ||
        buf[1] !== 0x50 ||
        buf[2] !== 0x4e ||
        buf[3] !== 0x47 ||
        buf.toString('ascii', 12, 16) !== 'IHDR'
      ) {
        return null
      }
      const width = buf.readUInt32BE(16)
      const height = buf.readUInt32BE(20)
      return width > 0 && height > 0 ? { width, height } : null
    } finally {
      fs.closeSync(fd)
    }
  } catch {
    return null
  }
}

export function resolveOutputPath(repoRoot, relOrAbs) {
  return path.isAbsolute(relOrAbs) ? relOrAbs : path.resolve(repoRoot, relOrAbs)
}

export function formatBytes(bytes) {
  if (bytes === null || bytes === undefined || !Number.isFinite(bytes)) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

export function checkBinary(name) {
  const res = spawnSync('which', [name], { encoding: 'utf8' })
  if (res.status === 0 && res.stdout.trim()) {
    return { found: true, path: res.stdout.trim() }
  }
  return { found: false, path: null }
}

export function probeVideo(videoPath) {
  const res = spawnSync(
    'ffprobe',
    ['-v', 'error', '-show_format', '-show_streams', '-of', 'json', videoPath],
    { encoding: 'utf8' },
  )
  if (res.status !== 0) {
    throw new Error(`ffprobe failed for ${videoPath}: ${(res.stderr || res.stdout || '').trim()}`)
  }
  const parsed = JSON.parse(res.stdout)
  const streams = Array.isArray(parsed.streams) ? parsed.streams : []
  const video = streams.find(s => s.codec_type === 'video')
  const audio = streams.find(s => s.codec_type === 'audio')
  if (!video) {
    throw new Error(`Exported MP4 has no video stream: ${videoPath}`)
  }
  const stat = fs.statSync(videoPath)
  const fps = parseFrameRate(video.avg_frame_rate || video.r_frame_rate)
  const durationSec = Number(parsed.format?.duration ?? video.duration ?? 0)
  return {
    path: videoPath,
    width: Number(video.width || 0),
    height: Number(video.height || 0),
    codec: String(video.codec_name || ''),
    fps: Number.isFinite(fps) ? Number(fps.toFixed(2)) : 0,
    durationSec: Number.isFinite(durationSec) ? Number(durationSec.toFixed(2)) : 0,
    bytes: stat.size,
    hasAudio: Boolean(audio),
  }
}

export function parseFrameRate(raw) {
  if (!raw || typeof raw !== 'string') return 0
  if (raw.includes('/')) {
    const [numStr, denStr] = raw.split('/')
    const num = Number(numStr)
    const den = Number(denStr)
    if (Number.isFinite(num) && Number.isFinite(den) && den > 0) return num / den
    return 0
  }
  const n = Number(raw)
  return Number.isFinite(n) ? n : 0
}

export function extractKeyframesWithFfmpeg(videoPath, outDir, demoId, durationSec) {
  fs.mkdirSync(outDir, { recursive: true })
  const dur = Math.max(0.1, Number(durationSec) || 1)
  const targets = [
    { name: `${demoId}-start.png`, ts: Math.min(0.25, dur * 0.05) },
    { name: `${demoId}-mid.png`, ts: dur * 0.5 },
    { name: `${demoId}-end.png`, ts: Math.max(0, dur - 0.15) },
  ]
  const written = []
  for (const target of targets) {
    const outPath = path.join(outDir, target.name)
    const res = spawnSync(
      'ffmpeg',
      ['-y', '-ss', target.ts.toFixed(3), '-i', videoPath, '-frames:v', '1', '-update', '1', '-q:v', '2', outPath],
      { encoding: 'utf8' },
    )
    if (res.status !== 0) {
      throw new Error(`ffmpeg keyframe extraction failed for ${target.name}: ${(res.stderr || '').trim()}`)
    }
    written.push(outPath)
  }
  return written
}
