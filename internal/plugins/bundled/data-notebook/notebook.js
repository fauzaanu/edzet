import { sql } from './database.js'

export const kinds = { markdown: 'Markdown', sql: 'SQL', go: 'Go', python: 'Python' }
export const pythonHelp = 'Install Python in Settings → Runtimes, then run this cell again. SQL and Go work offline without Python.'

const starterGo = `return map[string]any{
    "helper": "runner.go", "rows": input.prev.table.rows,
    "column": "Revenue", "label": "Quarter",
}`

const starterPython = `# Project the next quarter from average revenue growth.
{"helper": "helper.py", "rows": input["table"]["rows"],
 "column": "Revenue", "label": "Quarter", "compare": "Users"}`

export function createInitialContent({ name } = {}) {
  return serialize({
    version: 1, title: name?.replace(/\.edzet-nb$/i, '') || 'Quarterly review',
    cells: [
      { id: 'overview', kind: 'markdown', title: 'Overview', source:
        '# How fast are we growing?\nChoose **Run All** to load four quarters of sample data, compare revenue in Go and estimate next quarter with Python. SQL and Go work offline.' },
      { id: 'metrics', kind: 'sql', title: 'Quarterly metrics', source:
`CREATE TABLE IF NOT EXISTS quarterly_metrics (
  Quarter TEXT PRIMARY KEY, Revenue REAL, Users INTEGER
);
INSERT OR IGNORE INTO quarterly_metrics VALUES
  ('Q1', 42000, 840), ('Q2', 53600, 1020),
  ('Q3', 60800, 1240), ('Q4', 78500, 1480);
SELECT * FROM quarterly_metrics ORDER BY Quarter;` },
      { id: 'revenue', kind: 'go', title: 'Revenue by quarter', source: starterGo },
      { id: 'trend', kind: 'python', title: 'Growth and projection', source: starterPython },
    ],
  })
}

export function parse(text) {
  const book = JSON.parse(text.replace(/^\uFEFF/, ''))
  if (book?.version !== 1 || typeof book.title !== 'string' || !Array.isArray(book.cells)) {
    throw new Error('Expected a version 1 Data Notebook with a title and cells.')
  }
  const ids = new Set()
  for (const cell of book.cells) {
    if (!cell || typeof cell.id !== 'string' || !cell.id || ids.has(cell.id) ||
        typeof cell.kind !== 'string' || !Object.hasOwn(kinds, cell.kind) ||
        typeof cell.source !== 'string' || (cell.title != null && typeof cell.title !== 'string')) {
      throw new Error('Check that each cell has a unique ID, a supported kind and text source.')
    }
    ids.add(cell.id)
  }
  return book
}

export const serialize = book => JSON.stringify(book, null, 2) + '\n'

function scriptValue(result) {
  if (result.matrix) {
    const columns = Array.from({ length: result.matrix[0]?.length || 0 }, (_, i) => String(i + 1))
    return { table: { columns, rows: result.matrix } }
  }
  const v = result.value
  if (typeof v === 'string') return { text: v }
  if (v && typeof v === 'object' && ['text', 'table', 'kpis', 'svg', 'json', 'error'].some(key => Object.hasOwn(v, key))) {
    const { text, table, kpis, svg, json, error } = v
    return { text, table, kpis, svg, json, error }
  }
  return v == null && result.stdout ? {} : { json: v ?? null }
}

async function script(api, cell, input, signal) {
  const python = cell.kind === 'python'
  const run = python ? req => api.runtime.runPython(req) : req => api.runtime.runGo(req)
  const file = python ? 'helper.py' : 'runner.go'
  const code = cell.source
  if ((!python && code === starterGo && !input.prev?.table) || (python && code === starterPython && !input.table)) {
    throw new Error('Run the quarterly metrics SQL cell first, or choose Run All.')
  }
  if (python && code !== starterPython) {
    const confirmed = await api.ui.confirm({
      title: 'Run Python code?',
      message: 'Only run code you have reviewed and trust. Python can access your files, network and other programs with your permissions.',
      confirmLabel: 'Run Python',
    })
    if (!confirmed) throw new Error('Python execution canceled.')
  }
  signal.throwIfAborted()
  let result = await run({ code, input })
  let stdout = result.stdout || ''
  let runtimeMs = result.runtimeMs
  // A cell may pass its computed data to the fixed helper for its language.
  // No notebook-controlled path is ever sent to the host.
  if (result.ok && result.value?.helper === file) {
    signal.throwIfAborted()
    result = await run({ file, input: result.value })
    stdout += result.stdout || ''
    runtimeMs += result.runtimeMs
  }
  const value = result.ok ? scriptValue(result) : { error: result.error || 'Execution failed.' }
  if (stdout) value.stdout = stdout
  if (Number.isFinite(runtimeMs)) value.runtimeMs = runtimeMs
  return value
}

export async function execute(api, book, cell, python, signal) {
  const start = performance.now()
  const kind = cell.kind
  const engine = kind === 'sql' ? 'SQLite' : kinds[kind]
  let output = {}
  try {
    if (kind === 'sql') {
      const result = await sql(api.db, cell.source, { signal })
      output = result.rows ? { table: result } : { text: result.rowsAffected + ' rows affected' }
    } else if (kind === 'python' && python && !python.ready) {
      output = { error: python.installed ? 'Python is unavailable. Check Settings → Runtimes and try again.' : pythonHelp }
    } else if (kind !== 'markdown') {
      const cells = book.cells.slice(0, book.cells.indexOf(cell)).map(c => c.output ?? null)
      const prev = cells.at(-1) ?? null
      const table = cells.findLast(o => o?.ok && o.table)?.table ?? null
      output = await script(api, cell, { cells, prev, table }, signal)
    }
  } catch (error) {
    output = { error: error.message || String(error) }
  }
  if (kind === 'python' && /runtime is not installed/i.test(output.error)) output.error = pythonHelp
  return { ...output, ok: !output.error, kind, engine, runtimeMs: output.runtimeMs ?? Math.round(performance.now() - start) }
}

export function registerTools(api, refresh) {
  api.ai.registerTool({
    name: 'notebook_analyze_go',
    description: 'Analyze a numeric column of ordered rows with offline Go or count cells by kind and run status in a parsed Data Notebook. Does not execute notebook code.',
    inputSchema: {
      type: 'object', properties: {
        mode: { type: 'string', enum: ['analyze_rows', 'summarize_notebook'] },
        rows: { type: 'array', items: { type: 'object' } },
        column: { type: 'string', description: 'Numeric column, defaults to Revenue.' },
        label: { type: 'string', description: 'Label column, defaults to Quarter.' },
        notebook: { type: 'object', description: 'Parsed .edzet-nb JSON with cells.' },
      },
    },
    async execute(input) {
      const result = await api.runtime.runGo({ file: 'runner.go', input })
      if (!result.ok) throw new Error(result.error)
      return result.value
    },
  })
  api.ai.registerTool({
    name: 'notebook_sql_query',
    description: 'Run one SQL statement in the Data Notebook SQLite database shared in the current vault. Use positional ? parameters. Only write when requested. Returns up to 500 rows.',
    inputSchema: {
      type: 'object', required: ['sql'], properties: {
        sql: { type: 'string' }, params: { type: 'array', items: {} },
      },
    },
    async execute({ sql: source, params }) {
      const result = await sql(api.db, source, { params, single: true })
      refresh()
      return result
    },
  })
}
