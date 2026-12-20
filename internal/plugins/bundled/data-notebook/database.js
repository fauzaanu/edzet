// All notebooks in this vault share this plugin's main database.
export const vault = { scope: 'vault' }
export const quote = name => '"' + name.replaceAll('"', '""') + '"'

// api.db takes one statement at a time. Keep semicolons inside strings,
// quoted identifiers and comments intact. Go validates each statement again.
function statements(source) {
  const parts = []
  let start = 0
  let first = ''
  let returning = false
  for (let i = 0; i <= source.length; i++) {
    const c = source[i]
    if (i === source.length || c === ';') {
      if (first) parts.push({ sql: source.slice(start, i).trim(), first, returning })
      start = i + 1
      first = ''
      returning = false
    } else if (source.startsWith('--', i)) {
      const end = source.indexOf('\n', i + 2)
      i = end < 0 ? source.length - 1 : end
    } else if (source.startsWith('/*', i)) {
      const end = source.indexOf('*/', i + 2)
      if (end < 0) throw new Error('Unclosed SQL comment.')
      i = end + 1
    } else if (c === "'" || c === '"' || c === '`' || c === '[') {
      const close = c === '[' ? ']' : c
      while (true) {
        i = source.indexOf(close, i + 1)
        if (i < 0) throw new Error('Unclosed SQL quote.')
        if (close === ']' || source[i + 1] !== close) break
        i++
      }
    } else if (/[a-z_]/i.test(c)) {
      let j = i + 1
      while (j < source.length && /[a-z0-9_]/i.test(source[j])) j++
      const word = source.slice(i, j).toLowerCase()
      first ||= word
      returning ||= word === 'returning'
      i = j - 1
    }
  }
  if (!parts.length) throw new Error('Enter a SQL statement.')
  return parts
}

export async function sql(db, source, { params = [], single = false, signal } = {}) {
  const parts = statements(source)
  if (single && parts.length !== 1) throw new Error('Pass one SQL statement per tool call.')
  const last = parts.at(-1)
  const query = ['select', 'values', 'with', 'pragma', 'explain'].includes(last.first) || last.returning
  const writes = query ? parts.slice(0, -1) : parts
  if (writes.length === 1) {
    const result = await db.exec(writes[0].sql, query ? [] : params, vault)
    if (!query) return result
  } else if (writes.length) {
    const { results } = await db.transaction(writes.map(({ sql }) => ({ sql })), vault)
    if (!query) return { rowsAffected: results.reduce((n, r) => n + r.rowsAffected, 0) }
  }
  signal?.throwIfAborted()
  return db.query(last.sql, params, { ...vault, maxRows: single ? 500 : 2000 })
}

function csv(text) {
  const records = []
  let fields = []
  let value = ''
  let quoted = false
  let closed = false
  for (let i = 0; i <= text.length; i++) {
    const c = text[i]
    if (quoted) {
      if (c === undefined) throw new Error('Unclosed quoted CSV field.')
      if (c !== '"') value += c
      else if (text[i + 1] === '"') { value += '"'; i++ }
      else { quoted = false; closed = true }
    } else if (c === ',' || c === '\n' || c === '\r' || c === undefined) {
      if (c === ',' || fields.length || value || closed) fields.push(value)
      if (fields.length > 100) throw new Error('Import up to 100 columns at once.')
      value = ''
      closed = false
      if (c !== ',' && fields.length) {
        records.push(fields)
        fields = []
        if (records.length > 10001) throw new Error('Import up to 10,000 rows at once.')
      }
    } else if (closed || (c === '"' && value)) {
      throw new Error('Unexpected text around a CSV quote.')
    } else if (c === '"') quoted = true
    else value += c
  }
  const columns = (records.shift() || []).map(s => s.trim())
  if (records.some(row => row.length !== columns.length)) throw new Error('Check the number of fields in each CSV row.')
  return { columns, rows: records }
}

function jsonRows(text) {
  const records = JSON.parse(text)
  if (!Array.isArray(records) || records.some(r => !r || typeof r !== 'object' || Array.isArray(r))) {
    throw new Error('Choose a JSON array of flat objects.')
  }
  if (records.length > 10000) throw new Error('Import up to 10,000 rows at once.')
  const keys = new Set()
  for (const row of records) for (const key of Object.keys(row)) {
    if (row[key] !== null && typeof row[key] === 'object') throw new Error('Flatten nested JSON values before importing.')
    keys.add(key)
    if (keys.size > 100) throw new Error('Import up to 100 columns at once.')
  }
  const columns = [...keys]
  return { columns, rows: records.map(r => columns.map(k => Object.hasOwn(r, k) ? r[k] : null)) }
}

export async function importTable(db, file, signal) {
  if (file.size > 4 * 1024 * 1024) throw new Error('Choose a CSV or JSON file under 4 MiB.')
  const name = file.name.replace(/\.(csv|json)$/i, '').trim()
  if (!name || !/\.(csv|json)$/i.test(file.name)) throw new Error('Choose a named CSV or JSON file.')
  const text = (await file.text()).replace(/^\uFEFF/, '')
  signal.throwIfAborted()
  const isCSV = /\.csv$/i.test(file.name)
  const { columns, rows } = isCSV ? csv(text) : jsonRows(text)
  if (!columns.length || columns.length > 100 || !rows.length) {
    throw new Error('Import 1–10,000 rows with 1–100 columns.')
  }
  if (columns.some(c => !c.trim()) || new Set(columns.map(c => c.toLowerCase())).size !== columns.length) {
    throw new Error('Use a unique, nonempty name for each column.')
  }
  // Preserve identifiers with leading zeros. SQLite applies REAL affinity
  // only to columns whose nonempty values are all numeric.
  const definitions = columns.map((key, i) => {
    const values = rows.map(row => row[i]).filter(v => v !== null && v !== '')
    const numeric = values.length && values.every(v => isCSV
      ? /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:e[+-]?\d+)?$/i.test(v) && Number.isFinite(Number(v))
      : typeof v === 'number' && Number.isFinite(v))
    return quote(key) + (numeric ? ' REAL' : ' TEXT')
  })
  // CREATE (without replacement) and every bound INSERT commit together.
  const batch = [{ sql: 'CREATE TABLE ' + quote(name) + ' (' + definitions.join(', ') + ')' }]
  const group = '(' + columns.map(() => '?').join(',') + ')'
  const chunk = Math.floor(900 / columns.length)
  for (let i = 0; i < rows.length; i += chunk) {
    const page = rows.slice(i, i + chunk)
    batch.push({
      sql: 'INSERT INTO ' + quote(name) + ' VALUES ' + page.map(() => group).join(','),
      params: page.flat().map(v => isCSV && v === '' ? null : v),
    })
  }
  if (batch.length > 1000) throw new Error('Import fewer rows or columns at once.')
  await db.transaction(batch, vault)
  return name
}
