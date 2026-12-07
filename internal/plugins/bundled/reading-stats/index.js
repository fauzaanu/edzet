// Reading Time & Stats: a built-in Fusedocs plugin.
// It shows live counts in a dock panel, adds /stats and /reading-time, and
// lets AI chat measure a document through the reading_stats tool.

const WORDS_PER_MINUTE = 200
const number = new Intl.NumberFormat('en')

/** Reduces Markdown to the text a reader sees. */
function readableText(markdown) {
  return markdown
    .replace(/\r\n?/g, '\n')
    .replace(/^ {0,3}(```|~~~)[^\n]*$/gm, '')
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/^ {0,3}(#{1,6}|>+|[-+*]|\d+[.)])[ \t]+/gm, '')
    .replace(/[*_~`=]+/g, '')
}

/** Counts what is in a Markdown body. Thaana marks stay part of their word.
 *  The Fusedocs status strip uses the same rules (frontend/src/lib/editor/stats.ts),
 *  so the panel and the strip always show the same numbers. */
export function measure(markdown) {
  const text = readableText(typeof markdown === 'string' ? markdown : '')
  const words = text.match(/[\p{L}\p{N}][\p{L}\p{N}\p{M}'’-]*/gu)?.length ?? 0
  const sentences = (text.match(/[^.!?؟\n]+(?:[.!?؟]+|$)/gm) ?? []).filter(part => /[\p{L}\p{N}]/u.test(part)).length
  return {
    words,
    characters: [...text.replace(/\n/g, '')].length,
    charactersNoSpaces: [...text.replace(/\s/g, '')].length,
    paragraphs: text.split(/\n\s*\n/).filter(block => block.trim()).length,
    sentences,
    readingMinutes: words ? Math.max(1, Math.ceil(words / WORDS_PER_MINUTE)) : 0,
  }
}

function summary(stats) {
  const words = number.format(stats.words) + (stats.words === 1 ? ' word' : ' words')
  return stats.words ? words + ' · ' + stats.readingMinutes + ' min read' : 'No words yet'
}

export function activate(api) {
  /** One update function per mounted panel. */
  const views = new Set()
  const current = () => (api.editor.getActiveDocument() ? measure(api.editor.getContent()) : null)
  const refresh = stats => { for (const update of views) update(stats) }

  api.hooks.addAction('document:open', document => refresh(measure(document.body)))
  api.hooks.addAction('document:change', document => refresh(measure(document.body)))
  api.hooks.addAction('document:close', () => refresh(null))

  const panel = api.ui.registerPanel({
    id: 'stats',
    title: 'Reading Stats',
    defaultSide: 'right',
    render(container) {
      const root = document.createElement('div')
      root.className = 'reading-stats'
      const time = document.createElement('p')
      time.className = 'reading-stats-time'
      const grid = document.createElement('dl')
      const values = {}
      for (const [key, label] of [['words', 'Words'], ['characters', 'Characters'], ['paragraphs', 'Paragraphs'], ['sentences', 'Sentences']]) {
        const term = document.createElement('dt')
        term.textContent = label
        values[key] = document.createElement('dd')
        const cell = document.createElement('div')
        cell.append(values[key], term)
        grid.append(cell)
      }
      root.append(time, grid)
      container.append(root)

      const update = stats => {
        root.classList.toggle('reading-stats-empty', !stats)
        time.textContent = !stats ? 'Open a document to see stats' : stats.words ? stats.readingMinutes + ' min read' : 'Start writing'
        grid.hidden = !stats
        for (const key of Object.keys(values)) values[key].textContent = stats ? number.format(stats[key]) : '–'
      }
      update(current())
      views.add(update)
      return () => views.delete(update)
    },
  })

  api.commands.registerSlashCommand({
    id: 'stats',
    name: 'Reading Stats',
    description: 'Show word count and reading time',
    run() {
      panel.show()
      api.ui.notify(summary(measure(api.editor.getContent())))
    },
  })

  api.commands.registerSlashCommand({
    id: 'reading-time',
    name: 'Reading Time',
    description: 'Insert a reading time line',
    run(context) {
      const stats = measure(api.editor.getContent())
      context.insert('*' + (stats.readingMinutes || 1) + ' min read*')
    },
  })

  api.ai.registerTool({
    name: 'reading_stats',
    description: 'Count the words, characters, paragraphs and sentences of a document and estimate its reading time in minutes.',
    inputSchema: {
      type: 'object',
      properties: {
        documentId: { type: 'string', description: 'The document to measure. Defaults to the document open in the editor.' },
      },
    },
    async execute(args) {
      const id = typeof args?.documentId === 'string' ? args.documentId : ''
      const open = api.editor.getActiveDocument()
      if (!id && !open) throw new Error('No document is open. Pass documentId.')
      const target = id && id !== open?.id ? await api.workspace.getDocument(id) : { ...open, body: api.editor.getContent() }
      return { documentId: target.id, title: target.title, wordsPerMinute: WORDS_PER_MINUTE, ...measure(target.body) }
    },
  })
}
