// Editorial Theme: a built-in Edzet plugin.
// styles.css restyles the writing canvas. The html:css filter below puts a
// matching stylesheet under the document's own design, so a saved design
// still wins wherever the two disagree.

const SERIF = '"Iowan Old Style", "Palatino Linotype", Palatino, "Book Antiqua", Georgia, var(--writing-font, sans-serif), serif'

export const PUBLICATION_CSS = `
/* Editorial Theme */
body { font-family: ${SERIF}; line-height: 1.7; color: #1d1d1f; background: #fdfcf9; }
main { max-inline-size: 42rem; margin-inline: auto; }
h1, h2, h3, h4 { font-weight: 600; line-height: 1.2; letter-spacing: -.012em; }
h1 { font-size: 2.3em; margin-block: 0 .6em; }
h2 { font-size: 1.5em; margin-block: 1.9em .5em; }
h3 { font-size: 1.2em; margin-block: 1.6em .4em; }
p { margin-block: 0 1em; text-wrap: pretty; }
a { color: inherit; text-decoration-thickness: 1px; text-underline-offset: .18em; }
blockquote { margin-inline: 0; padding-inline-start: 1.1em; border-inline-start: 2px solid #b08d57; color: #4a4a4f; font-size: 1.06em; }
hr { inline-size: 28%; margin: 2.4em auto; border: 0; border-block-start: 1px solid #d6d0c2; }
th { font-weight: 600; text-align: start; border-block-end: 1px solid #1d1d1f; }
td { border-block-end: 1px solid #e4dfd3; }
th, td { padding: .45em .7em; }
mark { background: #f4e9c9; color: inherit; }
figure { margin-inline: 0; }
.media-caption { color: #6b6b70; font-size: .88em; text-align: center; }
@page { margin: 24mm 22mm; }
@media print {
  body { background: none; }
  h1, h2, h3 { break-after: avoid; }
  p { orphans: 3; widows: 3; }
}
`

// html:css priority bands (lower runs first, so its CSS ends up deeper in the cascade):
//   0-4   base resets
//   5     theme packs (this plugin)
//   10    the default: ordinary plugin styles
//   20+   final overrides
// Each filter puts its CSS in front of what it receives, so the document's saved design always comes last and wins.
const THEME_PRIORITY = 5

export function activate(api) {
  api.hooks.addFilter('html:css', css => PUBLICATION_CSS + '\n' + (typeof css === 'string' ? css : ''), THEME_PRIORITY)
}
