// Unit tests for dynamic merge field tokens ({{...}}) in the TypeScript docmodel twin.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const root = fileURLToPath(new URL('..', import.meta.url))
const testdata = fileURLToPath(new URL('../../internal/docmodel/testdata/', import.meta.url))

let server
let dm

before(async () => {
  server = await createServer({ root, configFile: false, logLevel: 'silent', server: { middlewareMode: true, hmr: false }, appType: 'custom' })
  dm = await server.ssrLoadModule('/src/lib/docmodel/index.ts')
})

after(async () => {
  await server?.close()
})

test('parses bare, Thaana, modifiers, escaped braces, and malformed modifiers', () => {
  const layout = dm.parseLayout({ dialect: 2 }).layout
  const body = [
    'Bare {{name}} and {{  Full Name  }} and {{ނަން}} and {{recipient_name}}.',
    'Mods: {{d1 | date:iso}} {{d2 | date:long}} {{d3 | date:dv}} {{d4 | format=date:dv}} {{c1 | currency:mvr}} {{n1 | number:2}} {{p1 | percent:1}}.',
    'Quoted: {{amt | format="currency:USD" | dir=ltr | default="No \\"value\\" \\\\ yet" | sample="USD 10.00"}}.',
    'Escaped: \\{{literal}} and {{{wrapped}}}.',
  ].join('\n\n') + '\n'

  const doc = dm.parse(body, layout)
  assert.deepEqual(doc.warnings ?? [], [])
  const fields = dm.extractMergeFields(doc)
  const byName = Object.fromEntries(fields.map((f) => [f.name, f]))
  assert.equal(byName['ނަން'].count, 1)
  assert.equal(byName['Full Name'].count, 1)
  assert.equal(byName['d3'].format, 'date:dv')
  assert.equal(byName['c1'].format, 'currency:MVR')
  assert.equal(byName['n1'].format, 'number:2')
  assert.equal(byName['p1'].format, 'percent:1')
  assert.equal(byName['amt'].format, 'currency:USD')
  assert.equal(byName['amt'].dir, 'ltr')
  assert.equal(byName['amt'].default, 'No "value" \\ yet')
  assert.equal(byName['amt'].sample, 'USD 10.00')
  assert.equal(byName['literal'], undefined)
  assert.equal(byName['wrapped'].count, 1)

  const badDoc = dm.parse('{{a | bogus}} {{b | dir=up}} {{c | format=nope}} {{d | }} {{e | date:dv | x=1}}\n', layout)
  const badWarns = (badDoc.warnings ?? []).filter((w) => w.code === dm.Warn.BadValue)
  assert.equal(badWarns.length, 5)
  const badFields = Object.fromEntries(dm.extractMergeFields(badDoc).map((f) => [f.name, f]))
  assert.equal(badFields['e'].format, 'date:dv')
})

test('formatMergeToken round-trips and formatMergeValue matches Go formatting', () => {
  const token = dm.formatMergeToken('  amount ', {
    format: 'currency:mvr',
    dir: 'ltr',
    default: '0 "MVR" \\',
    sample: 'MVR 1,200.00',
  })
  assert.equal(token, '{{amount | currency:MVR | dir=ltr | default="0 \\"MVR\\" \\\\" | sample="MVR 1,200.00"}}')

  assert.equal(dm.formatMergeValue('2026-01-15', 'date:dv'), '15 ޖަނަވަރީ 2026')
  assert.equal(dm.formatMergeValue('2026-01-15', 'date:long'), '15 January 2026')
  assert.equal(dm.formatMergeValue('2026-01-15', 'date:iso'), '2026-01-15')
  assert.equal(dm.formatMergeValue('bad-date', 'date:dv'), 'bad-date')
  assert.equal(dm.formatMergeValue('1234567.895', 'currency:USD'), '$1,234,567.90')
  assert.equal(dm.formatMergeValue('-100', 'currency:USD'), '-$100.00')
  assert.equal(dm.formatMergeValue('100', 'currency:EUR'), 'EUR 100.00')
  assert.equal(dm.formatMergeValue('-42.5', 'currency:MVR'), '-MVR 42.50')
  assert.equal(dm.formatMergeValue('99.999', 'number:2'), '100.00')
  assert.equal(dm.formatMergeValue('1250', 'percent'), '1250%')
  assert.equal(dm.formatMergeValue('15.5%', 'percent:2'), '15.50%')
  assert.equal(dm.formatMergeValue('-0.004', 'percent:2'), '0.00%')
  assert.equal(dm.validMergeFieldName('ނަން'), true)
  assert.equal(dm.validMergeFieldName('a|b'), false)
  assert.equal(dm.validMergeFieldName('a'.repeat(101)), false)
})

test('extractMergeFields scans body, table, list, callout, footnote, headers, footers, and watermark', () => {
  const input = JSON.parse(readFileSync(testdata + 'mail-merge.input.json', 'utf8'))
  const { layout } = dm.parseLayoutJSON(JSON.stringify(input.layout))
  const doc = dm.parse(input.body, layout, { direction: input.direction })
  const fields = dm.extractMergeFields(doc)
  const byName = Object.fromEntries(fields.map((f) => [f.name, f]))

  assert.deepEqual(byName['މައުޟޫޢު'].locations, ['body'])
  assert.deepEqual(byName['amount'].locations, ['table'])
  assert.deepEqual(byName['email'].locations, ['list'])
  assert.deepEqual(byName['note'].locations, ['callout'])
  assert.deepEqual(byName['approver'].locations, ['footnote:fn1'])
  assert.deepEqual(byName['ref_no'].locations, ['header:default'])
  assert.deepEqual(byName['organization'].locations, ['footer:default'])
  assert.deepEqual(byName['recipient_id'].locations, ['watermark'])
  assert.equal(byName['not_a_field'], undefined)
})

test('renderHTML resolves mergeValues across body and bands, escapes HTML, converts newlines, and warns on unresolved', () => {
  const input = JSON.parse(readFileSync(testdata + 'mail-merge.input.json', 'utf8'))
  const { layout } = dm.parseLayoutJSON(JSON.stringify(input.layout))
  const doc = dm.parse(input.body, layout, { direction: input.direction })
  const res = dm.resolve(doc, {})

  const values = {
    'މައުޟޫޢު': 'ރަސްމީ ސިޓީ',
    'ނަން': 'އައިޝަތު <script>alert(1)</script>',
    'Full Name': 'Aishath\nMohamed',
    'ތާރީޚް': '2026-01-15',
    item: 'Laptop',
    qty: '1200.4',
    amount: '15250.5',
    discount: '12.5',
    ref_no: 'GOV/2026/001',
    issue_date: '2026-02-20',
    approver: 'ޑިރެކްޓަރ',
  }
  const { html, warnings } = dm.renderHTML(res, {
    title: input.title,
    date: '2026-01-15',
    bands: true,
    mergeValues: values,
    warnUnresolvedMerge: true,
  })
  assert.ok(!html.includes('ez-merge-field'))
  assert.ok(!html.includes('<script>'))
  assert.ok(html.includes('<bdi><span class="ez-th" lang="dv">އައިޝަތު</span> &lt;script&gt;alert(1)&lt;/script&gt;</bdi>'))
  assert.ok(html.includes('<bdi dir="ltr">Aishath<br>Mohamed</bdi>'))
  assert.ok(html.includes('<bdi>15 <span class="ez-th" lang="dv">ޖަނަވަރީ</span> 2026</bdi>'))
  assert.ok(html.includes('<bdi dir="ltr">MVR 15,250.50</bdi>'))
  assert.ok(html.includes('<bdi dir="ltr">GOV/2026/001</bdi>'))
  assert.ok(html.includes('<bdi>20 <span class="ez-th" lang="dv">ފެބްރުއަރީ</span> 2026</bdi>'))
  assert.ok(html.includes('<bdi><span class="ez-th" lang="dv">މިސާލު އިދާރާ</span></bdi>'))
  assert.equal(warnings.length, 1)
  assert.equal(warnings[0].code, dm.Warn.UnresolvedMerge)
  assert.ok(warnings[0].message.includes('recipient_name'))

  // Prototype keys must not accidentally resolve
  const protoDoc = dm.parse('{{toString}} {{constructor}}\n', dm.parseLayout({ dialect: 2 }).layout)
  const protoRes = dm.resolve(protoDoc, {})
  const protoOut = dm.renderHTML(protoRes, { mergeValues: {}, warnUnresolvedMerge: true })
  assert.equal(protoOut.warnings.length, 2)
  assert.ok(!protoOut.html.includes('function'))
})

test('applyMergeValues, resolveMergeText, upgrade, and plainMarkdownWithMerge', () => {
  const { layout } = dm.parseLayout({
    dialect: 2,
    headers: { default: { start: 'Ref: {{ref | dir=ltr}}' } },
    watermark: { text: 'COPY - {{client}}' },
  })
  const doc = dm.parse('Hello **{{recipient_name}}**, total {{amount | currency:MVR | default="0"}}.\n', layout)
  assert.equal(dm.plainMarkdown(doc), 'Hello **{{recipient_name}}**, total {{amount}}.\n')
  assert.equal(dm.plainMarkdownWithMerge(doc, { recipient_name: 'Ali_B', amount: '1200' }), 'Hello **Ali\\_B**, total MVR 1,200.00.\n')

  const applied = dm.applyMergeValues(doc, { ref: 'R-1', client: 'Acme', recipient_name: 'Ali', amount: '50' })
  assert.equal(dm.extractMergeFields(doc).length, 4)
  assert.equal(dm.extractMergeFields(applied).length, 0)
  assert.equal(applied.layout.watermark.text, 'COPY - Acme')

  const resolvedText = dm.resolveMergeText('Hi {{a}}, literal \\{{keep}}, escaped \\\\{{a}}, triple \\\\\\{{keep}}, path \\\\server\\share {{a}}, missing {{missing}}', { a: 'World' })
  assert.equal(resolvedText.text, 'Hi World, literal {{keep}}, escaped \\World, triple \\{{keep}}, path \\\\server\\share World, missing ')
  assert.equal(resolvedText.warnings.length, 1)
  assert.equal(resolvedText.warnings[0].code, dm.Warn.UnresolvedMerge)

  // Markdown cell injection neutralization matches Go PlainMarkdownWithMerge.
  const injDoc = dm.parse('{{a}}\n\n{{b}}\n\n{{c}}\n\n{{d}}\n\n{{e}}\n\n{{f}}\n\n{{g}}\n\nPhone: {{phone}}\n', layout)
  const injMD = dm.plainMarkdownWithMerge(injDoc, {
    a: 'Hello\n\n---\n\n# Injected',
    b: '# Heading',
    c: '> Blockquote',
    d: '---',
    e: '- bullet',
    f: '1. ordered',
    g: '![alt](https://evil.example/x.png)',
    phone: '+960 777-1234',
  })
  assert.ok(!injMD.includes('\n---\n'))
  assert.ok(!injMD.includes('\n# '))
  assert.ok(injMD.includes('\\# Heading'))
  assert.ok(injMD.includes('\\> Blockquote'))
  assert.ok(injMD.includes('\\---'))
  assert.ok(injMD.includes('\\- bullet'))
  assert.ok(injMD.includes('1\\. ordered'))
  assert.ok(injMD.includes('\\!\\[alt\\](https://evil.example/x.png)'))
  assert.ok(injMD.includes('Phone: +960 777-1234'))

  const src = 'Keep {{literal}} in d1.\n'
  const upgraded = dm.upgrade(src).body
  assert.equal(dm.renderedText(dm.parse(src, dm.defaultLayout(), { dialect: 1 })), dm.renderedText(dm.parse(upgraded, dm.parseLayout({ dialect: 2 }).layout)))
})
