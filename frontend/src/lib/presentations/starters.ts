// The starter decks on the Presentations Home. Each builds a real deck with
// slides to write over, stored in the same body format as any other deck.
import { defaultSettings, newSlide, serialize, setPlaceholder, syncThemeV1, type Deck, type LayoutDef, type Theme } from './deck'

export interface DeckStarter {
  id: string
  name: string
  /** Tooltip saying what the starter creates. */
  hint: string
  /** Title of the new presentation. */
  title: string
  blank?: boolean
  build: (title: string) => Deck
}

type SlideSpec = [layout: string, placeholders: Record<string, string>]

function deck(slides: SlideSpec[], theme?: Partial<Theme>): Deck {
  const result: Deck = { settings: defaultSettings(), slides: [] }
  Object.assign(result.settings.theme, theme)
  for (const [layout, placeholders] of slides) {
    const slide = newSlide(result, layout)
    for (const [name, text] of Object.entries(placeholders)) setPlaceholder(slide, name, text)
    result.slides.push(slide)
  }
  return result
}

const list = (...lines: string[]) => lines.map(line => '- ' + line).join('\n')

export const DECK_STARTERS: DeckStarter[] = [
  {
    id: 'blank', name: 'Blank deck', hint: 'Create a deck with one title slide', title: 'Untitled presentation', blank: true,
    build: title => deck([['title', { title }]]),
  },
  {
    id: 'pitch', name: 'Pitch', hint: 'Create a five-slide pitch: problem, solution, plan and ask', title: 'Pitch',
    build: title => deck([
      ['title', { title, subtitle: 'One line that says what this is' }],
      ['title-content', { title: 'The problem', body: list('Who has it', 'What it costs them today', 'Why now') }],
      ['two-column', { title: 'Our solution', left: list('What it does', 'How it works'), right: list('What changes', 'What it replaces') }],
      ['title-content', { title: 'Plan', body: list('First milestone', 'Next milestone', 'What we need') }],
      ['section', { title: 'The ask', subtitle: 'What you want from this audience' }],
    ], { accent: '#1d4ed8', accent2: '#0f766e' }),
  },
  {
    id: 'talk', name: 'Talk', hint: 'Create a lecture outline: agenda, sections, summary and questions', title: 'Talk',
    build: title => deck([
      ['title', { title, subtitle: 'Speaker · Date' }],
      ['title-content', { title: 'Agenda', body: list('First topic', 'Second topic', 'Third topic') }],
      ['section', { title: 'First topic', subtitle: 'What the audience should take away' }],
      ['title-content', { title: 'Key idea', body: list('Main point', 'Supporting example', 'Why it matters') }],
      ['title-content', { title: 'Summary', body: list('First takeaway', 'Second takeaway', 'Third takeaway') }],
      ['section', { title: 'Questions', subtitle: 'Thank you' }],
    ], { background: '#10172a', text: '#f1f5f9', accent: '#5eead4', accent2: '#fbbf24' }),
  },
  {
    id: 'bilingual', name: 'Dhivehi and English', hint: 'Create a bilingual deck with Dhivehi on the right and English on the left', title: 'Bilingual presentation',
    build: () => deck([
      ['title', { title: 'ސުރުޚީ', subtitle: 'Presentation title' }],
      ['two-column', { title: 'ތަޢާރަފް · Introduction',
        left: list('First point', 'Second point', 'Third point'),
        right: list('ފުރަތަމަ ނުކުތާ', 'ދެވަނަ ނުކުތާ', 'ތިންވަނަ ނުކުތާ') }],
      ['title-content', { title: 'ޚުލާސާ · Summary', body: list('ފުރަތަމަ ނުކުތާ', 'First point') }],
      ['section', { title: 'ޝުކުރިއްޔާ', subtitle: 'Thank you' }],
    ], { accent: '#0f766e' }),
  },
]

/** The stored body of a starter deck. */
export const starterBody = (starter: DeckStarter, title: string) => serialize(starter.build(title))

/** Builds a starter deck upgraded to Design System v2 with a chosen theme/pack. */
export function starterBodyWithTheme(starter: DeckStarter, title: string, theme: Theme, layouts?: Record<string, LayoutDef>): string {
  const built = starter.build(title)
  const nextTheme: Theme = JSON.parse(JSON.stringify(theme))
  if (nextTheme.roles) syncThemeV1(nextTheme)
  built.settings.design = 2
  built.settings.theme = nextTheme
  if (layouts && Object.keys(layouts).length) {
    built.settings.layouts = JSON.parse(JSON.stringify(layouts))
  }
  return serialize(built)
}
