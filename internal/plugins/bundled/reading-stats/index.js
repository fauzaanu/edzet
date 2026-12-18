// Reading Time & Stats: a built-in Edzet plugin.
// It shows live counts in the status bar and a dock panel, adds /stats and
// /reading-time, and lets AI chat measure the open document through the
// reading_stats tool. Counting is Edzet's own (api.editor.getStats(), the same
// rules as the status strip), so every surface shows the same numbers. This
// plugin only rescales the reading time to the reader's chosen speed.

const DEFAULT_WPM = 200
const number = new Intl.NumberFormat('en')
let teardown = null

export function activate(api) {
  /** The reading speed setting, kept within the range the settings form allows. */
  const speed = value => {
    const wpm = Number(value)
    return Number.isFinite(wpm) && wpm >= 60 && wpm <= 600 ? wpm : DEFAULT_WPM
  }
  let wpm = DEFAULT_WPM
  /** Edzet's counts for a document body (or the open document) with reading time at the chosen speed. */
  const measure = text => {
    const stats = typeof text === 'string' ? api.editor.getStats(text) : api.editor.getStats()
    return { ...stats, wordsPerMinute: wpm, readingMinutes: stats.words ? Math.max(1, Math.ceil(stats.words / wpm)) : 0 }
  }
  /** Edzet's counts for the open document with reading time at the chosen speed, or null. */
  const current = () => {
    if (!api.editor.getActiveDocument()) return null
    return measure()
  }
  const summary = stats => {
    if (!stats || !stats.words) return 'No words yet'
    return number.format(stats.words) + (stats.words === 1 ? ' word' : ' words') + ' · ' + stats.readingMinutes + ' min read'
  }

  /** One update function per mounted panel. */
  const views = new Set()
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

  // The status bar item replaces the strip's own counts while it shows.
  const status = api.ui.registerStatusItem({
    id: 'status',
    align: 'left',
    priority: 50,
    text: summary(current()),
    tooltip: 'Reading time at your reading speed. Click for Reading Stats.',
    icon: 'Gauge',
    replacesCoreSlot: 'document-stats',
    when: ctx => !!ctx.document,
    onClick() { panel.toggle() },
  })

  let lastText = null
  let lastTooltip = null
  let pendingTimer = null

  const refresh = () => {
    if (pendingTimer !== null) {
      clearTimeout(pendingTimer)
      pendingTimer = null
    }
    const stats = current()
    const text = summary(stats)
    const tooltip = stats ? 'Reading time at ' + stats.wordsPerMinute + ' words per minute. Click for Reading Stats.' : 'Reading Stats'
    if (text !== lastText || tooltip !== lastTooltip) {
      lastText = text
      lastTooltip = tooltip
      status.update({ text, tooltip })
    }
    for (const update of views) update(stats)
  }
  const scheduleRefresh = () => {
    if (pendingTimer !== null) clearTimeout(pendingTimer)
    pendingTimer = setTimeout(refresh, 150)
  }
  api.hooks.addAction('document:open', refresh)
  api.hooks.addAction('document:change', scheduleRefresh)
  api.hooks.addAction('document:close', refresh)
  api.settings.onChange(values => { wpm = speed(values?.wordsPerMinute); refresh() })
  void api.settings.get('wordsPerMinute').then(value => { wpm = speed(value); refresh() }).catch(() => undefined)

  api.commands.registerSlashCommand({
    id: 'stats',
    name: 'Reading Stats',
    description: 'Show word count and reading time',
    run() {
      panel.show()
      api.ui.notify(summary(current()))
    },
  })

  api.commands.registerSlashCommand({
    id: 'reading-time',
    name: 'Reading Time',
    description: 'Insert a reading time line',
    run(context) {
      context.insert('*' + (current()?.readingMinutes || 1) + ' min read*')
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
      if (!id || (open && id === open.id)) {
        if (!open) throw new Error('No document is open. Pass documentId to measure a specific document.')
        return { documentId: open.id, title: open.title, ...current() }
      }
      const doc = await api.workspace.getDocument(id)
      if (!doc) throw new Error('Document not found: ' + id)
      return { documentId: doc.id, title: doc.title, ...measure(doc.body ?? '') }
    },
  })

  teardown = () => {
    if (pendingTimer !== null) {
      clearTimeout(pendingTimer)
      pendingTimer = null
    }
  }
}

export function deactivate() {
  teardown?.()
  teardown = null
}
