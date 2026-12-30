import { builtinData, schemaData } from './assets'
import { parseLengthText, type Length } from './values'
import type { BlockKind } from './types'

export interface PropSpec {
  name: string
  groups: string[]
  type: string
  values?: string[]
  trueValue?: string
  units?: string[]
  min?: string | number
  max?: string | number
  css?: string
  minLen?: Length
  maxLen?: Length
  minNum?: number
  maxNum?: number
}

export interface SchemaFile {
  version: number
  limits: {
    attrsPerList: number
    depth: number
    inlineDepth: number
    tableColumns: number
    tableRows: number
    styleDepth: number
    listLevels: number
    operations: number
    stringLength: number
  }
  contexts: Record<string, string[]>
  properties: PropSpec[]
  containers: Record<string, { kind: BlockKind; leaf?: boolean }>
  css: { inheritable: string[] }
}

export interface StyleProfile {
  id: string
  name: string
  defaults: Record<string, unknown>
  styles: Record<string, Record<string, unknown>>
}

export type ProfileID = 'english' | 'dhivehi'

/** A detached snapshot suitable for editing and saving in edzet_layout. */
export function builtinProfile(id: ProfileID): StyleProfile {
  return structuredClone(builtin().profiles[id])
}

export interface BuiltinFile {
  styleSelectors: Record<string, string>
  profiles: Record<ProfileID, StyleProfile>
  styles: Record<string, Record<string, unknown>>
  styleOrder: string[]
  pageSizes: Record<string, { width: string; height: string }>
  page: { size: string; orientation: string; margins: Record<string, string>; columnGap: string }
  defaults: Record<string, string>
  alphabets: Record<string, string[]>
  listFormats: string[]
  bullets: string[]
  months: Record<string, string[]>
  colors: Record<string, string>
  captions: Record<string, string>
  callouts: Record<string, string>
  presets: Record<string, { direction?: string; layout: Record<string, unknown> }>
}

let loaded: {
  schema: SchemaFile
  builtin: BuiltinFile
  inheritable: Set<string>
  specIndex: Map<string, Map<string, PropSpec>>
} | null = null

function load() {
  if (loaded) return loaded
  const schema = structuredClone(schemaData) as SchemaFile
  const builtin = structuredClone(builtinData) as BuiltinFile
  for (const spec of schema.properties) {
    if (spec.type === 'length') {
      if (typeof spec.min === 'string') {
        const l = parseLengthText(spec.min)
        if (!l) throw new Error('docmodel assets: bad min ' + spec.min)
        spec.minLen = l
      }
      if (typeof spec.max === 'string') {
        const l = parseLengthText(spec.max)
        if (!l) throw new Error('docmodel assets: bad max ' + spec.max)
        spec.maxLen = l
      }
    } else if (spec.type === 'int' || spec.type === 'number') {
      if (typeof spec.min === 'number') spec.minNum = spec.min
      if (typeof spec.max === 'number') spec.maxNum = spec.max
    }
  }
  const specIndex = new Map<string, Map<string, PropSpec>>()
  for (const [context, groups] of Object.entries(schema.contexts)) {
    const groupSet = new Set(groups)
    const byName = new Map<string, PropSpec>()
    for (const spec of schema.properties) {
      if (!byName.has(spec.name) && spec.groups.some((g) => groupSet.has(g))) {
        byName.set(spec.name, spec)
      }
    }
    specIndex.set(context, byName)
  }
  loaded = { schema, builtin, inheritable: new Set(schema.css.inheritable), specIndex }
  return loaded
}

export function lookupSpec(context: string, name: string): PropSpec | null {
  return load().specIndex.get(context)?.get(name) ?? null
}

export function schema(): SchemaFile {
  return load().schema
}

export function builtin(): BuiltinFile {
  return load().builtin
}

export function inheritable(): Set<string> {
  return load().inheritable
}

/** Names of the bundled layout presets. */
export function presets(): string[] {
  return ['report', 'letter', 'letter-dv', 'memo', 'form', 'apa7', 'mla9', 'chicago17', 'ieee', 'thesis', 'academic-dv']
}

/** A preset's layout and document direction. */
export function preset(name: string): { layout: Record<string, unknown>; direction: string } | null {
  const p = builtin().presets[name]
  if (!p) return null
  return { layout: structuredClone(p.layout), direction: p.direction ?? '' }
}

export function builtinStyles(): string[] {
  return [...builtin().styleOrder]
}
