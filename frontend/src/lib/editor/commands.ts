import {
  CheckSquare, Code, Film, Heading1, Heading2, Heading3, Highlighter, Image, ImagePlus, List, ListOrdered,
  Minus, Music, Quote, Sparkles, Table,
} from '@lucide/svelte'

/** Slash tokens. Plugins may not register a token that is listed here. */
export const commands = [
  { token: 'ai', label: 'inlineAI', icon: Sparkles, text: '' },
  { token: 'imagine', label: 'imagine', icon: ImagePlus, text: '' },
  { token: 'h1', label: 'heading1', icon: Heading1, text: '# ' },
  { token: 'h2', label: 'heading2', icon: Heading2, text: '## ' },
  { token: 'h3', label: 'heading3', icon: Heading3, text: '### ' },
  { token: 'bullet', label: 'bulletList', icon: List, text: '- ' },
  { token: 'numbered', label: 'numberedList', icon: ListOrdered, text: '1. ' },
  { token: 'todo', label: 'todoList', icon: CheckSquare, text: '- [ ] ' },
  { token: 'quote', label: 'blockquote', icon: Quote, text: '> ' },
  { token: 'divider', label: 'divider', icon: Minus, text: '---\n' },
  { token: 'code', label: 'codeBlock', icon: Code, text: '```\n\n```\n', from: 4 },
  { token: 'table', label: 'tableBlock', icon: Table },
  { token: 'image', label: 'mediaImage', icon: Image, media: 'image' },
  { token: 'video', label: 'mediaVideo', icon: Film, media: 'video' },
  { token: 'audio', label: 'mediaAudio', icon: Music, media: 'audio' },
  { token: 'highlight', label: 'highlight', icon: Highlighter, text: '==highlight==', from: 2, to: 11 },
] as const

/** The Markdown blocks the action slip offers on an empty line. */
export const blockCommands = commands.filter(item => item.token !== 'ai' && item.token !== 'imagine')
