import { WritingService as writing } from '../../../bindings/fusedocs/internal/desktop'
import { DocumentKind, type Document, type LetterMetadata, type Section, type StoryOutline } from '../../../bindings/fusedocs/internal/model'

export { writing }

export interface Draft {
  document: Document
  letter: LetterMetadata | null
  outline: StoryOutline | null
  sections: Section[]
}

export async function readDraft(id: string): Promise<Draft> {
  for (let attempt = 0; attempt < 3; attempt++) {
    const document = await writing.GetDocument(id)
    const [letter, outline, sections] = await Promise.all([
      document.kind === DocumentKind.DocumentLetter ? writing.GetLetter(id) : null,
      document.kind === DocumentKind.DocumentStory ? writing.GetOutline(id) : null,
      document.kind === DocumentKind.DocumentStory ? writing.ListSections(id) : null,
    ])
    if ((await writing.GetDocument(id)).version === document.version) {
      return { document, letter, outline, sections: sections ?? [] }
    }
  }
  throw new Error('The document is changing. Try again in a moment.')
}
