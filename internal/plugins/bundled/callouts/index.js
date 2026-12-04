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
/* One calm tinted card: no outer border, no bar. Mirrors in RTL on its own. */
.markdown-content blockquote.fd-callout {
  --fd-callout: var(--accent);
  --fd-callout-icon: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Ccircle cx='12' cy='12' r='10'/%3E%3Cpath d='M12 16v-4'/%3E%3Cpath d='M12 8h.01'/%3E%3C/svg%3E");
  margin-block: .8em;
  padding: .85em 1.1em .95em;
  border: 0;
  border-radius: 10px;
  background: color-mix(in srgb, var(--fd-callout) 6%, transparent);
  color: var(--ink);
}
.markdown-content blockquote.fd-callout-tip { --fd-callout: var(--success); --fd-callout-icon: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5'/%3E%3Cpath d='M9 18h6'/%3E%3Cpath d='M10 22h4'/%3E%3C/svg%3E"); }
.markdown-content blockquote.fd-callout-important { --fd-callout: light-dark(#7a4fc4, #b99cf0); --fd-callout-icon: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M22 17a2 2 0 0 1-2 2H6.828a2 2 0 0 0-1.414.586l-2.202 2.202A.71.71 0 0 1 2 21.286V5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2z'/%3E%3Cpath d='M12 7v4'/%3E%3Cpath d='M12 15h.01'/%3E%3C/svg%3E"); }
.markdown-content blockquote.fd-callout-warning { --fd-callout: var(--warning, light-dark(#b06000, #fdd663)); --fd-callout-icon: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3'/%3E%3Cpath d='M12 9v4'/%3E%3Cpath d='M12 17h.01'/%3E%3C/svg%3E"); }
.markdown-content blockquote.fd-callout-caution { --fd-callout: var(--danger); --fd-callout-icon: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M2.586 16.726A2 2 0 0 1 2 15.312V8.688a2 2 0 0 1 .586-1.414l4.688-4.688A2 2 0 0 1 8.688 2h6.624a2 2 0 0 1 1.414.586l4.688 4.688A2 2 0 0 1 22 8.688v6.624a2 2 0 0 1-.586 1.414l-4.688 4.688a2 2 0 0 1-1.414.586H8.688a2 2 0 0 1-1.414-.586z'/%3E%3Cpath d='M12 8v4'/%3E%3Cpath d='M12 16h.01'/%3E%3C/svg%3E"); }
.markdown-content blockquote.fd-callout > .fd-callout-title {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-block: 0 .4em;
  color: var(--fd-callout);
  font-family: var(--ui-font);
  font-size: 11px;
  font-weight: 600;
  line-height: 16px;
  letter-spacing: .02em;
}
.markdown-content blockquote.fd-callout > .fd-callout-title::before {
  content: '';
  flex: none;
  inline-size: 16px;
  block-size: 16px;
  background: currentColor;
  -webkit-mask: var(--fd-callout-icon) center / 16px no-repeat;
  mask: var(--fd-callout-icon) center / 16px no-repeat;
}
.markdown-content blockquote.fd-callout:dir(rtl) > .fd-callout-title { direction: rtl; }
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
