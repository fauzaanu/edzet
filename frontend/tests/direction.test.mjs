// Headless checks for document-level RTL detection, ordered list rendering,
// explicit direction overrides, and LTR UI chrome preservation. Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
import {
  detectBlockDirection,
  detectDocumentDirection,
  normalizeDocumentDirection,
  resolveDocumentDirection,
} from '../src/lib/editor/direction.ts'

const root = fileURLToPath(new URL('..', import.meta.url))

const stored = new Map()
if (!globalThis.localStorage) {
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: key => stored.get(key) ?? null,
      setItem: (key, value) => void stored.set(key, String(value)),
      removeItem: key => void stored.delete(key),
      clear: () => void stored.clear(),
    },
  })
}
if (!globalThis.navigator) {
  Object.defineProperty(globalThis, 'navigator', {
    configurable: true,
    value: { platform: 'MacIntel' },
  })
}
if (!globalThis.window) {
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: {
      innerWidth: 1280,
      innerHeight: 800,
      addEventListener: () => {},
      removeEventListener: () => {},
    },
  })
}

const dhivehiWorksheet = `# ދިވެހި ކްލާސް ވޯކްޝީޓް

## ބައި 1: ހުސްތަން ފުރިހަމަކުރާށެވެ!

1. މުސްކުޅި ބަގީޗާގައި ވާ ލުނބޯގަހަށް ވާހަކަ ދެއްކުނީ _____________________ އެވެ.
2. "ރޯޝަން" ގެ ސިފަ ހުންނަނީ ކޮން ކުލައަކުން؟ _____________________ ހޫނުވެގެން.
3. _____ ގެ އިދިކޮޅު ލަފުޒަކީ ކޮބާ؟

## ބައި 2: ރަނގަޅު ޖަވާބު އިޚްތިޔާރުކުރޭ!

1. ތިރީގައިވާ ބަސްތަކުގެ ތެރެއިން "ފެށުނު" ގެ އިދިކޮޅަކީ ކޮބާ؟
   ހ. މ
   ށ. ބ
   ނ. ލ
`

test('detectBlockDirection skips Markdown prefixes, numbers, quotes, blanks, code, and URLs', () => {
  assert.equal(detectBlockDirection('1. މުސްކުޅި ބަގީޗާ'), 'rtl')
  assert.equal(detectBlockDirection('2. "ރޯޝަން" ގެ ސިފަ'), 'rtl')
  assert.equal(detectBlockDirection('3. _____ ގެ އިދިކޮޅު'), 'rtl')
  assert.equal(detectBlockDirection('_____\nހ. މ\nށ. ބ\nނ. ލ'), 'rtl')
  assert.equal(detectBlockDirection('> "ފެށުނު" ގެ ޖަވާބު'), 'rtl')
  assert.equal(detectBlockDirection('# ބައި 1: ހުސްތަން'), 'rtl')
  assert.equal(detectBlockDirection('- [x] މާލެ'), 'rtl')
  assert.equal(detectBlockDirection('1. هذه جملة عربية'), 'rtl')
  assert.equal(detectBlockDirection('> שלום עולם'), 'rtl')
  assert.equal(detectBlockDirection('1. "English" item'), 'ltr')
  assert.equal(detectBlockDirection('```js\nconst x = 1;\n```\nދިވެހި ޖުމްލަ'), 'rtl')
  assert.equal(detectBlockDirection('```\nދިވެހި\n```\nPlain English'), 'ltr')
  assert.equal(detectBlockDirection('[ދިވެހި](assets/a-very-long-english-name.png)'), 'rtl')
  assert.equal(detectBlockDirection('---'), null)
  assert.equal(detectBlockDirection('_____'), null)
  assert.equal(detectBlockDirection('12345'), null)
})

test('resolveDocumentDirection handles auto detection with English titles and explicit overrides', () => {
  assert.equal(normalizeDocumentDirection(undefined), 'auto')
  assert.equal(normalizeDocumentDirection('RTL'), 'rtl')
  assert.equal(normalizeDocumentDirection('ltr'), 'ltr')
  assert.equal(normalizeDocumentDirection('invalid'), 'auto')

  assert.equal(detectDocumentDirection(dhivehiWorksheet, 'worksheet arabic'), 'rtl')
  assert.equal(resolveDocumentDirection('auto', dhivehiWorksheet, 'worksheet arabic'), 'rtl')
  assert.equal(resolveDocumentDirection('ltr', dhivehiWorksheet, 'worksheet arabic'), 'ltr')
  assert.equal(resolveDocumentDirection('rtl', 'Plain English notes.', 'Notes'), 'rtl')
  assert.equal(resolveDocumentDirection('auto', '', 'ސިޓީ'), 'rtl')
  assert.equal(resolveDocumentDirection('auto', '', 'Notes'), 'ltr')
  assert.equal(resolveDocumentDirection('auto', '', ''), 'ltr')
})

test('renderMarkdown keeps ordered list markers and items aligned in the same direction and code LTR', async () => {
  const { renderMarkdown } = await server.ssrLoadModule('/src/lib/markdown.ts')
  const autoList = renderMarkdown(
    '1. ތިރީގައިވާ ބަސްތަކުގެ ތެރެއިން\n   - ހ. މ\n   - ށ. ބ\n2. "ރޯޝަން" ގެ ސިފަ',
    'auto',
  )
  assert.match(autoList, /^<ol dir="rtl">/)
  assert.doesNotMatch(autoList, /<li[^>]*dir="auto"/)
  assert.doesNotMatch(autoList, /<ul[^>]*dir="auto"/)

  const explicitRTL = renderMarkdown('1. Item\n\n```go\nfmt.Println(1)\n```', 'rtl')
  assert.match(explicitRTL, /^<ol>/)
  assert.match(explicitRTL, /<pre dir="ltr"><code[^>]*>/)
})

let server

before(async () => {
  const stub = `
    export class RuntimeError extends Error {}
    export const Call = { ByName: async () => [], RuntimeError }
    export class CancellablePromise extends Promise { cancel() {} }
    export const Browser = { OpenURL: async () => undefined }
    export const Clipboard = { SetText: async () => true, Text: async () => '' }
    export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
    export const isDesktopRuntime = () => false
  `
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-direction', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    server: { middlewareMode: true },
    optimizeDeps: { noDiscovery: true },
    plugins: [
      {
        name: 'edzet-runtime-stub',
        enforce: 'pre',
        resolveId(id) {
          if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime'
        },
        load(id) {
          if (id === '\0edzet-runtime') return stub
        },
      },
    ],
  })
})

after(async () => {
  await server?.close()
})

test('ThaanaEditor sets dir=rtl on writing-body while keeping UI chrome LTR and Status exposes the document direction selector', async () => {
  const { render } = await server.ssrLoadModule('svelte/server')
  const { default: ThaanaEditor } = await server.ssrLoadModule('/src/lib/editor/ThaanaEditor.svelte')
  const { default: Status } = await server.ssrLoadModule('/src/lib/components/Status.svelte')
  const { editor } = await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')

  const rtlRender = render(ThaanaEditor, {
    props: {
      documentId: 'doc-1',
      title: 'worksheet arabic',
      value: dhivehiWorksheet,
      direction: 'auto',
      oninput: () => {},
      onsetup: () => {},
    },
  })
  assert.match(rtlRender.body, /class="writing-body[^"]*"[^>]*dir="rtl"/)
  assert.match(rtlRender.body, /class="markdown-content" dir="rtl" lang="dv"/)
  assert.doesNotMatch(rtlRender.body, /<li[^>]*dir="auto"/)

  const forcedLTR = render(ThaanaEditor, {
    props: {
      documentId: 'doc-1',
      title: 'worksheet arabic',
      value: dhivehiWorksheet,
      direction: 'ltr',
      oninput: () => {},
      onsetup: () => {},
    },
  })
  assert.match(forcedLTR.body, /class="writing-body[^"]*"[^>]*dir="ltr"/)
  assert.match(forcedLTR.body, /class="markdown-content" dir="ltr" lang="en"/)

  editor.draft = {
    document: {
      id: 'doc-1',
      version: 1,
      createdAt: '',
      updatedAt: '',
      deletedAt: null,
      customTypeId: null,
      projectId: 'proj-1',
      folderId: null,
      kind: 'note',
      title: 'worksheet arabic',
      body: dhivehiWorksheet,
      direction: 'auto',
      styleId: null,
      position: 0,
    },
  }
  const status = () => render(Status).body
  const auto = status()
  assert.match(auto, /<button[^>]*aria-label="Document direction"[^>]*title="Auto-detect document direction \(currently RTL\)"[^>]*role="combobox"/)
  const expectedTitles = {
    rtl: 'Force right-to-left document direction',
    ltr: 'Force left-to-right document direction',
    auto: 'Auto-detect document direction (currently RTL)',
  }
  for (const id of ['rtl', 'ltr', 'auto']) {
    editor.draft.document.direction = id
    const markup = status()
    assert.match(markup, new RegExp('<option value="' + id + '"[^>]*>'))
    assert.match(markup, new RegExp('<button[^>]*aria-label="Document direction"[^>]*title="' + expectedTitles[id].replace(/[()]/g, '\\$&') + '"'))
    assert.doesNotMatch(markup, /direction-pill|direction-option/)
  }

  const { default: App } = await server.ssrLoadModule('/src/App.svelte')
  const appRender = render(App)
  assert.match(appRender.body, /class="app[^"]*" lang="en" dir="ltr"/)
  assert.match(appRender.body, /class="writing-pane[^"]*" dir="ltr"/)
  assert.match(appRender.body, /class="writing-body[^"]*" dir="rtl"/)

  editor.draft = null
})
