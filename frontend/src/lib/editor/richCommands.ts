// Insert commands for rich documents. Running one upgrades a classic document.
import {
  Asterisk, Columns2, FileSignature, Image, MessageSquareWarning, PanelTop, SeparatorHorizontal, Sigma,
  Square, SquareCheck, TableOfContents, TextCursorInput, Columns3,
} from '@lucide/svelte'

export interface RichCommand {
  token: string
  label: string
  icon: typeof Image
  /** The Markdown inserted. `‸` marks where the caret goes. */
  text: string
  /** Goes inside the current line instead of on its own block. */
  inline?: boolean
}

export const richCommands: RichCommand[] = [
  { token: 'pagebreak', label: 'Page break', icon: SeparatorHorizontal, text: ':::pagebreak' },
  { token: 'colbreak', label: 'Column break', icon: Columns3, text: ':::colbreak' },
  { token: 'columns', label: 'Columns', icon: Columns2, text: ':::columns{count=2}\n‸First column\n\n:::colbreak\n\nSecond column\n:::' },
  { token: 'callout', label: 'Callout', icon: MessageSquareWarning, text: ':::callout{type=info title="Note"}\n‸Text\n:::' },
  { token: 'box', label: 'Box', icon: Square, text: ':::box{border="1pt solid #888888" padding=8pt}\n‸Text\n:::' },
  { token: 'richtable', label: 'Merged table', icon: PanelTop, text: ':::table{borders=all}\n| Column 1 | Column 2 |\n| --- | --- |\n|  |  |\n:::' },
  { token: 'signature', label: 'Signature block', icon: FileSignature, text: ':::grid{cols="1fr 1fr" gap=20mm}\n:::cell{align=center}\n{spaceBefore=36pt borderTop="0.75pt solid #000000"}\n‸Signature\n:::\n:::cell{align=center}\n{spaceBefore=36pt borderTop="0.75pt solid #000000"}\nDate\n:::\n:::' },
  { token: 'toc', label: 'Contents', icon: TableOfContents, text: ':::toc{depth=3 title="Contents"}' },
  { token: 'footnote', label: 'Footnote', icon: Asterisk, text: '[^‸]', inline: true },
  { token: 'figure', label: 'Captioned image', icon: Image, text: '{width=60% align=center caption="{n}: Caption"}' },
  { token: 'blank', label: 'Blank line', icon: TextCursorInput, text: '{blank:4cm}‸', inline: true },
  { token: 'checkbox', label: 'Checkbox', icon: SquareCheck, text: '{check} ‸', inline: true },
  { token: 'math', label: 'Math', icon: Sigma, text: '$$\n‸E = mc^2\n$$' },
]

/** The next free footnote id in a body. */
export function nextFootnote(body: string): string {
  for (let n = 1; ; n++) if (!body.includes('[^' + n + ']')) return String(n)
}
