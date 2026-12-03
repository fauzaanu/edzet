// Callouts & Admonitions: a built-in FuseDocs plugin.
// A blockquote whose first line is a marker such as [!NOTE] renders as a
// callout card on the canvas and in chat. The Markdown stays a plain
// blockquote, so it reads well in any other editor and in exports.

const KINDS = {
  NOTE: 'Note',
  TIP: 'Tip',
  IMPORTANT: 'Important',
  WARNING: 'Warning',
  CAUTION: 'Caution',
}

// <blockquote ...><p ...>[!KIND] followed by a line break, more text, or the end of the paragraph.
const MARKER = /<blockquote([^>]*)>\s*<p([^>]*)>\s*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*(?:<br\s*\/?>\s*|\n)?(\s*<\/p>)?/gi

/** Rewrites marked blockquotes in rendered HTML. */
export function renderCallouts(html) {
  if (typeof html !== 'string' || !html.includes('[!')) return html
  return html.replace(MARKER, (_match, quote, paragraph, kind, empty) => {
    const key = kind.toUpperCase()
    const title = '<p class="fd-callout-title" dir="ltr">' + KINDS[key] + '</p>'
    return '<blockquote' + quote + ' class="fd-callout fd-callout-' + key.toLowerCase() + '">' + title +
      (empty ? '' : '<p' + paragraph + '>')
  })
}

const STYLES = `
.markdown-content blockquote.fd-callout {
  --fd-callout: var(--accent);
  margin-block: .6em;
  padding: .65em .95em .7em;
  border: 1px solid color-mix(in srgb, var(--fd-callout) 22%, transparent);
  border-inline-start: 3px solid var(--fd-callout);
  border-radius: 8px;
  background: color-mix(in srgb, var(--fd-callout) 7%, transparent);
}
.markdown-content blockquote.fd-callout-tip { --fd-callout: var(--success); }
.markdown-content blockquote.fd-callout-important { --fd-callout: light-dark(#7a4fc4, #b99cf0); }
.markdown-content blockquote.fd-callout-warning { --fd-callout: light-dark(#9a6700, #e0b040); }
.markdown-content blockquote.fd-callout-caution { --fd-callout: var(--danger); }
.markdown-content blockquote.fd-callout > .fd-callout-title {
  margin-block: 0 .25em;
  color: var(--fd-callout);
  font-family: var(--ui-font);
  font-size: .75rem;
  font-weight: 700;
  letter-spacing: .05em;
  text-transform: uppercase;
}
.markdown-content blockquote.fd-callout > :last-child { margin-block-end: 0; }
.markdown-content blockquote.fd-callout > .fd-callout-title + * { margin-block-start: 0; }
`

export function activate(api) {
  api.ui.injectCSS(STYLES)
  api.hooks.addFilter('markdown:afterRender', renderCallouts)

  const commands = [
    { id: 'callout', kind: 'NOTE', name: 'Callout', description: 'Insert a note callout' },
    { id: 'tip', kind: 'TIP', name: 'Tip Callout', description: 'Insert a tip callout' },
    { id: 'warning', kind: 'WARNING', name: 'Warning Callout', description: 'Insert a warning callout' },
  ]
  for (const command of commands) {
    api.commands.registerSlashCommand({
      id: command.id,
      name: command.name,
      description: command.description,
      run: context => context.insert('> [!' + command.kind + ']\n> '),
    })
  }
}
