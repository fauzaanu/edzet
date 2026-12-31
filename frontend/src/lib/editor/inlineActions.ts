// Pure rules for the inline action slip: which actions are offered, when a
// slash opens it, how a result is compared with the text it replaces and how
// the kept changes become the text that is applied.

export type ScopeKind = 'selection' | 'paragraph' | 'line'
export type Verb = 'polish' | 'grammar' | 'translate' | 'continue' | 'ask' | 'insert' | 'draft' | 'image'
export type InlineActionName = 'polish' | 'grammar' | 'translate' | 'continue' | 'rewrite' | 'insert' | 'imagine'

export interface LastAction {
  verb: Verb
  label: string
  instruction: string
  language: string
}

export interface BlockCommand { token: string; label: string }

/** A plugin-registered inline action, as the slip offers it. */
export interface InlineActionOptionInput {
  key: string
  label: string
  hint?: string
  icon?: string
  scope?: 'selection' | 'line' | 'both'
}

export interface ActionOption {
  id: string
  kind: 'verb' | 'again' | 'design' | 'block' | 'plugin' | 'merge-field'
  verb?: Verb
  label: string
  hint: string
  /** The instruction this option runs with, when it carries one. */
  instruction?: string
  language?: string
  /** Picking the option asks for a prompt before it can run. */
  needsPrompt?: boolean
  /** The block command this option inserts. */
  token?: string
  /** A plugin option's Lucide icon name. */
  icon?: string
  /** The plugin action this option runs. */
  pluginAction?: InlineActionOptionInput
}

export const verbLabels: Record<Verb, string> = {
  polish: 'Polish', grammar: 'Grammar', translate: 'Translate', continue: 'Continue',
  ask: 'Ask', insert: 'Insert', draft: 'Draft', image: 'Image',
}

const hints: Record<Verb, string> = {
  polish: 'Tighten wording, keep the meaning',
  grammar: 'Spelling, grammar and flow',
  translate: '',
  continue: 'Write what comes next',
  ask: '',
  insert: 'Write new text here',
  draft: 'Write from your prompt',
  image: 'Generate an image',
}

export const continueInstruction =
  'Continue the document from here with the next paragraph, matching its language, voice and tense.'

const thaana = /[ހ-޿]/g

/** Thaana text is translated to English by default, everything else to Dhivehi. */
export function defaultTranslation(text: string) {
  const letters = text.replace(/[\s\d\p{P}\p{S}]/gu, '')
  const count = letters.match(thaana)?.length ?? 0
  return letters.length && count * 2 >= letters.length ? 'English' : 'Dhivehi'
}

export function wordCount(text: string) {
  return text.trim() ? text.trim().split(/\s+/).length : 0
}

export function scopeLabel(kind: ScopeKind, text: string) {
  if (kind === 'line') return 'New line'
  if (kind === 'paragraph') return 'Paragraph'
  const count = wordCount(text)
  return 'Selection · ' + count + (count === 1 ? ' word' : ' words')
}

/** A selection never starts or ends on white space. */
export function trimScope(text: string, start: number, end: number) {
  while (start < end && /\s/.test(text[start])) start++
  while (end > start && /\s/.test(text[end - 1])) end--
  return { start, end, text: text.slice(start, end) }
}

/** Finds rendered selected text in its Markdown source, only when it is unambiguous. */
export function locateSelection(raw: string, selected: string) {
  const text = selected.trim()
  if (!text) return null
  const start = raw.indexOf(text)
  if (start < 0 || raw.indexOf(text, start + 1) >= 0) return null
  return { start, end: start + text.length }
}

/**
 * A slash opens the actions only on an empty line. It stays an ordinary
 * character mid-sentence and while an IME is composing.
 */
export function slashOpensActions(value: string, start: number, end: number, composing: boolean) {
  if (composing || start !== end) return false
  const from = value.lastIndexOf('\n', start - 1) + 1
  const next = value.indexOf('\n', start)
  return !value.slice(from, next < 0 ? value.length : next).trim()
}

export function isActionsShortcut(event: {
  key: string; code?: string; metaKey: boolean; ctrlKey: boolean; altKey: boolean; shiftKey: boolean
  isComposing?: boolean; keyCode?: number
}) {
  if (event.isComposing || event.keyCode === 229 || event.altKey || event.shiftKey) return false
  // The physical key keeps the shortcut working on a Thaana layout.
  return (event.metaKey || event.ctrlKey) && (event.key.toLowerCase() === 'k' || event.code === 'KeyK')
}

function matches(label: string, query: string) {
  return label.toLowerCase().includes(query)
}

function verbOption(verb: Verb, extra: Partial<ActionOption> = {}): ActionOption {
  return { id: verb, kind: 'verb', verb, label: verbLabels[verb], hint: hints[verb], ...extra }
}

export function actionOptions(input: {
  query: string
  kind: ScopeKind
  text: string
  last: LastAction | null
  design: boolean
  image: boolean
  allowMergeField?: boolean
  dhivehiEnabled?: boolean
  languages: readonly { id: string; name: string; native: string }[]
  blocks: readonly BlockCommand[]
  pluginActions?: readonly InlineActionOptionInput[]
}): ActionOption[] {
  const typed = input.query.trim()
  const query = typed.toLowerCase()
  const line = input.kind === 'line'
  const target = input.dhivehiEnabled ? defaultTranslation(input.text) : ''
  const design: ActionOption = { id: 'design', kind: 'design', label: 'Design', hint: 'Open HTML Design' }
  const blockOption = (block: BlockCommand): ActionOption =>
    ({ id: 'block-' + block.token, kind: 'block', label: block.label, hint: '/' + block.token, token: block.token })

  const pluginOptions = (input.pluginActions ?? [])
    .filter(entry => (entry.scope ?? 'both') === 'both' || (entry.scope === 'line') === line)
    .filter(entry => !query || matches(entry.label, query) || matches(entry.hint ?? '', query))
    .map((entry): ActionOption => ({ id: entry.key, kind: 'plugin', label: entry.label, hint: entry.hint ?? '',
      icon: entry.icon, pluginAction: entry }))

  if (query.startsWith('/')) {
    const token = query.slice(1)
    return line ? input.blocks.filter(block => block.token.startsWith(token) || matches(block.label, token)).map(blockOption) : []
  }

  const options: ActionOption[] = []
  if (!line) {
    const again = input.last && input.last.verb !== 'draft' && input.last.verb !== 'image' ? input.last : null
    if (again && !query) {
      options.push({ id: 'again', kind: 'again', verb: again.verb, label: 'Again: ' + again.label,
        hint: again.instruction || 'Repeat your last action', instruction: again.instruction, language: again.language })
    }
    const verbs = [
      verbOption('polish'), verbOption('grammar'),
      verbOption('translate', { hint: target ? 'To ' + target : 'Choose a language', language: target }), verbOption('continue'),
    ]
    options.push(...verbs.filter(option => !query || matches(option.label, query)))
    if (query) {
      const named = /^(?:translate\s+)?(?:to|into)\s+(.+)$/i.exec(typed)?.[1].trim()
      const languageQuery = query === 'to' ? '' : named?.toLowerCase() ?? query
      const languages = input.languages.filter(language =>
        (input.dhivehiEnabled || language.id !== 'dv' || languageQuery !== '') &&
        (language.name.toLowerCase().startsWith(languageQuery) || language.native.toLowerCase().startsWith(languageQuery)),
      )
      for (const language of languages) {
        options.push(verbOption('translate', { id: 'to-' + language.name, label: 'To ' + language.name,
          hint: language.native, language: language.name }))
      }
      if (named && !languages.length && named.length <= 80) {
        options.push(verbOption('translate', { id: 'to-custom', label: 'Translate', hint: 'To ' + named, language: named }))
      }
    }
    if (input.kind === 'selection' && input.allowMergeField !== false) {
      const mergeField: ActionOption = {
        id: 'make-merge-field',
        kind: 'merge-field',
        label: 'Make Dynamic Field',
        hint: 'Turn selection into {{field}}',
      }
      if (!query || matches(mergeField.label, query) || matches('merge field', query)) {
        options.push(mergeField)
      }
    }
    if (input.design && (!query || matches(design.label, query))) options.push(design)
    options.push(...pluginOptions)
    if (query) {
      options.push(verbOption('ask', { hint: '“' + typed + '”', instruction: typed }))
      options.push(verbOption('insert', { hint: '“' + typed + '”', instruction: typed }))
    }
    return options
  }

  const prompted: Verb[] = input.image ? ['draft', 'image'] : ['draft']
  if (!query || matches(verbLabels.continue, query)) options.push(verbOption('continue'))
  const named = prompted.filter(verb => !query || matches(verbLabels[verb], query))
  options.push(...named.map(verb => verbOption(verb, { needsPrompt: true })))
  if (input.design && (!query || matches(design.label, query))) options.push(design)
  options.push(...pluginOptions)
  options.push(...input.blocks.filter(block => !query || block.token.startsWith(query) || matches(block.label, query)).map(blockOption))
  if (query) {
    const free = prompted.filter(verb => !named.includes(verb))
      .map(verb => verbOption(verb, { id: verb + '-free', hint: '“' + typed + '”', instruction: typed }))
    // A typed prompt drafts by default, ahead of any matching block.
    options.unshift(...free)
  }
  return options
}

/** The backend action and instruction a verb runs with. */
export function verbRequest(verb: Verb, kind: ScopeKind, instruction: string): {
  action: InlineActionName; instruction: string
} {
  const styled = (text: string) => text.trim()
  switch (verb) {
    case 'polish': return { action: 'polish', instruction: styled('') }
    case 'grammar': return { action: 'grammar', instruction: styled('') }
    case 'translate': return { action: 'translate', instruction: styled('') }
    case 'continue': return kind === 'line'
      ? { action: 'insert', instruction: styled(continueInstruction) }
      : { action: 'continue', instruction: styled('') }
    case 'ask': return { action: 'rewrite', instruction: styled(instruction) }
    case 'image': return { action: 'imagine', instruction: instruction.trim() }
    default: return { action: 'insert', instruction: styled(instruction) }
  }
}

export function jobLabel(label: string, instruction: string) {
  return [label, instruction.trim() && '“' + instruction.trim() + '”'].filter(Boolean).join(' · ')
}

/** Blank lines that keep inserted text a block of its own. */
export function insertPadding(source: string, at: number) {
  const lineStart = at === 0 || source[at - 1] === '\n'
  const lineEnd = at >= source.length || source[at] === '\n'
  // Mid-sentence text joins the sentence. At the start of a paragraph it stands before it.
  if (!lineEnd) return { before: '', after: lineStart ? '\n\n' : '' }
  const prefix = source.slice(0, at)
  const suffix = source.slice(at)
  const pad = (text: string, run: number) => text.trim() ? '\n'.repeat(Math.max(0, 2 - run)) : ''
  if (!lineStart && !prefix.trim()) return { before: '', after: '' }
  return {
    before: pad(prefix, prefix.match(/\n+$/)?.[0].length ?? 0),
    after: pad(suffix, suffix.match(/^\n+/)?.[0].length ?? 0),
  }
}

export type DiffSegment = { text: string } | { del: string; ins: string }

const isChange = (segment: DiffSegment): segment is { del: string; ins: string } => 'del' in segment

/** A word-level comparison. Neighbouring edits join into one change. */
export function diffWords(before: string, after: string): DiffSegment[] {
  if (before === after) return before ? [{ text: before }] : []
  const allBefore = before.match(/\s+|\S+/g) ?? []
  const allAfter = after.match(/\s+|\S+/g) ?? []
  // Most edits touch a small part of the text. The words both versions start
  // and end with are set aside, and only what lies between them is compared.
  const shorter = Math.min(allBefore.length, allAfter.length)
  let head = 0
  while (head < shorter && allBefore[head] === allAfter[head]) head++
  let tail = 0
  while (tail < shorter - head && allBefore[allBefore.length - 1 - tail] === allAfter[allAfter.length - 1 - tail]) tail++
  const a = allBefore.slice(head, allBefore.length - tail)
  const b = allAfter.slice(head, allAfter.length - tail)
  const leading = allBefore.slice(0, head).join('')
  const trailing = tail ? allBefore.slice(allBefore.length - tail).join('') : ''
  if (a.length * b.length > 4_000_000) {
    return [...(leading ? [{ text: leading }] : []), { del: a.join(''), ins: b.join('') }, ...(trailing ? [{ text: trailing }] : [])]
  }
  const width = b.length + 1
  const table = new Uint32Array((a.length + 1) * width)
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      table[i * width + j] = a[i] === b[j] ? table[(i + 1) * width + j + 1] + 1
        : Math.max(table[(i + 1) * width + j], table[i * width + j + 1])
    }
  }
  const raw: DiffSegment[] = leading ? [{ text: leading }] : []
  const push = (text: string, del: string, ins: string) => {
    const last = raw.at(-1)
    if (text) {
      if (last && !isChange(last)) last.text += text
      else raw.push({ text })
    } else if (last && isChange(last)) {
      last.del += del
      last.ins += ins
    } else raw.push({ del, ins })
  }
  let i = 0
  let j = 0
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) { push(a[i], '', ''); i++; j++ }
    else if (j < b.length && (i === a.length || table[i * width + j + 1] >= table[(i + 1) * width + j])) { push('', '', b[j]); j++ }
    else { push('', a[i], ''); i++ }
  }
  if (trailing) push(trailing, '', '')
  // White space between two edits belongs to one change, so a phrase toggles whole.
  const joined: DiffSegment[] = []
  for (let index = 0; index < raw.length; index++) {
    const segment = raw[index]
    const previous = joined.at(-1)
    const next = raw[index + 1]
    // One unchanged word between two deletions, or two additions, is an artefact of alignment.
    const sameKind = !!previous && !!next && isChange(previous) && isChange(next)
      && ((!previous.ins && !next.ins) || (!previous.del && !next.del))
    if (!isChange(segment) && (!segment.text.trim() || (sameKind && wordCount(segment.text) === 1))
        && previous && isChange(previous) && next && isChange(next)) {
      previous.del += segment.text + next.del
      previous.ins += segment.text + next.ins
      index++
    } else joined.push(isChange(segment) ? { ...segment } : { ...segment })
  }
  return joined
}

export function changeCount(segments: readonly DiffSegment[]) {
  return segments.filter(isChange).length
}

/** The text that results from keeping some changes and reverting the others. */
export function resultText(segments: readonly DiffSegment[], kept: readonly boolean[]) {
  let index = 0
  return segments.map(segment => isChange(segment) ? (kept[index++] ? segment.ins : segment.del) : segment.text).join('')
}

/** A result that rewrites most of the text reads better as a whole than as a diff. */
export function mostlyRewritten(segments: readonly DiffSegment[]) {
  let changed = 0
  let total = 0
  for (const segment of segments) {
    const size = isChange(segment) ? Math.max(wordCount(segment.del), wordCount(segment.ins)) : wordCount(segment.text)
    total += size
    if (isChange(segment) && segment.del.trim()) changed += size
  }
  return total > 0 && changed / total > 0.6
}

/** Button labels stay within three words. */
export function shortLabel(label: string) {
  return wordCount(label) <= 3
}
