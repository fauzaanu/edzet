// Table of Contents: a built-in FuseDocs plugin.
// /toc inserts a nested list of the document's headings. AI chat can do the
// same through the generate_toc tool, which also refreshes an existing list.

const DEFAULT_TITLE = 'Contents'
const CONTENTS_TITLE = /^(table of contents|contents)$/i

function plain(text) {
  return text
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[*_~`=]+/g, '')
    .trim()
}

/** The headings of a Markdown body, in order, skipping fenced code. */
export function listHeadings(markdown, maxDepth = 3) {
  const found = []
  let fence = ''
  for (const line of markdown.replace(/\r\n?/g, '\n').split('\n')) {
    const mark = /^ {0,3}(`{3,}|~{3,})/.exec(line)
    if (mark) {
      if (!fence) fence = mark[1][0]
      else if (mark[1][0] === fence) fence = ''
      continue
    }
    if (fence) continue
    const heading = /^ {0,3}(#{1,6})[ \t]+(.+?)[ \t]*#*[ \t]*$/.exec(line)
    if (!heading) continue
    const text = plain(heading[2])
    if (text && !CONTENTS_TITLE.test(text)) found.push({ level: heading[1].length, text })
  }
  // A single leading H1 is the document title, not a section.
  const titles = found.filter(item => item.level === 1)
  const sections = titles.length === 1 && found[0].level === 1 ? found.slice(1) : found
  return sections.filter(item => item.level <= maxDepth)
}

/** A "## Contents" section with one nested bullet per heading. */
export function buildTOC(headings, title = DEFAULT_TITLE) {
  if (!headings.length) return ''
  const top = Math.min(...headings.map(item => item.level))
  const lines = headings.map(item => '  '.repeat(item.level - top) + '- ' + item.text)
  return '## ' + title + '\n\n' + lines.join('\n') + '\n'
}

/** Replaces an existing contents section, or places a new one under the title. */
export function placeTOC(markdown, toc) {
  const lines = markdown.replace(/\r\n?/g, '\n').split('\n')
  const isHeading = line => /^ {0,3}#{1,6}[ \t]+\S/.test(line)
  const start = lines.findIndex(line => isHeading(line) && CONTENTS_TITLE.test(plain(line.replace(/^ {0,3}#{1,6}[ \t]+/, '').replace(/[ \t]*#*[ \t]*$/, ''))))
  const block = toc.trimEnd().split('\n')
  if (start >= 0) {
    // The section runs over blank lines and list items after its heading.
    let end = start + 1
    while (end < lines.length && (!lines[end].trim() || /^\s*[-+*][ \t]+/.test(lines[end]))) end++
    const rest = lines.slice(end)
    return [...lines.slice(0, start), ...block, ...(rest.length ? ['', ...rest] : [''])].join('\n')
  }
  const first = lines.findIndex(line => line.trim())
  if (first >= 0 && /^ {0,3}#[ \t]+\S/.test(lines[first])) {
    let after = first + 1
    while (after < lines.length && !lines[after].trim()) after++
    return [...lines.slice(0, first + 1), '', ...block, '', ...lines.slice(after)].join('\n')
  }
  return [...block, '', ...lines.slice(Math.max(first, 0))].join('\n')
}

export function activate(api) {
  api.commands.registerSlashCommand({
    id: 'toc',
    name: 'Table of Contents',
    description: 'Insert a list of headings',
    run(context) {
      const toc = buildTOC(listHeadings(api.editor.getContent()))
      if (!toc) api.ui.notify('Add headings to build a table of contents.')
      else context.insert(toc)
    },
  })

  api.ai.registerTool({
    name: 'generate_toc',
    description: 'Build a Markdown table of contents from the headings of the document open in the editor. Set insert to true to place it in the document, replacing an existing contents section.',
    inputSchema: {
      type: 'object',
      properties: {
        insert: { type: 'boolean', description: 'Write the table of contents into the open document. Defaults to false, which only returns it.' },
        maxDepth: { type: 'integer', minimum: 1, maximum: 6, description: 'Deepest heading level to include. Defaults to 3.' },
        title: { type: 'string', description: 'Heading of the contents section. Defaults to Contents.' },
      },
    },
    execute(args) {
      const open = api.editor.getActiveDocument()
      if (!open) throw new Error('No document is open in the editor.')
      const depth = Number.isInteger(args?.maxDepth) ? Math.min(6, Math.max(1, args.maxDepth)) : 3
      const title = typeof args?.title === 'string' && args.title.trim() ? args.title.trim().slice(0, 80) : DEFAULT_TITLE
      const body = api.editor.getContent()
      const headings = listHeadings(body, depth)
      const markdown = buildTOC(headings, title)
      let inserted = false
      if (args?.insert === true && markdown) inserted = api.editor.setContent(placeTOC(body, markdown))
      return { documentId: open.id, title: open.title, headings, markdown, inserted }
    },
  })
}
