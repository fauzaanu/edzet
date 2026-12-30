// Unit tests for pure editor merge-field authoring, autocomplete, extraction, and filename preview helpers.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const root = fileURLToPath(new URL('..', import.meta.url))

let server
let mf
let dm

before(async () => {
  server = await createServer({
    root,
    configFile: false,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false },
    appType: 'custom',
  })
  mf = await server.ssrLoadModule('/src/lib/editor/mergeFields.ts')
  dm = await server.ssrLoadModule('/src/lib/docmodel/index.ts')
})

after(async () => {
  await server?.close()
})

test('suggestFieldName handles Thaana, Latin, codes, currency, dates, email, punctuation, and long text', () => {
  assert.equal(mf.suggestFieldName('މުޙައްމަދު ޢަލީ'), 'މުޙައްމަދު_ޢަލީ')
  assert.equal(mf.suggestFieldName('  ރަސްމީ   ތާރީޚް  '), 'ރަސްމީ_ތާރީޚް')
  assert.equal(mf.suggestFieldName('Ahmed Ali'), 'ahmed_ali')
  assert.equal(mf.suggestFieldName('INV-2026-001'), 'inv_2026_001')
  assert.equal(mf.suggestFieldName('MVR 1,500.00'), 'amount')
  assert.equal(mf.suggestFieldName('USD 250.50'), 'amount')
  assert.equal(mf.suggestFieldName('$1,200.00'), 'amount')
  assert.equal(mf.suggestFieldName('2026-01-15'), 'date')
  assert.equal(mf.suggestFieldName('ali@example.com'), 'email')
  assert.equal(mf.suggestFieldName(''), 'field')
  assert.equal(mf.suggestFieldName('   ---...!!!   '), 'field')
  assert.equal(mf.suggestFieldName('{{}} | {}'), 'field')

  const longLatin = mf.suggestFieldName('word '.repeat(40))
  assert.ok(dm.validMergeFieldName(longLatin))
  assert.ok(Array.from(longLatin).length <= 60)

  const longThaana = mf.suggestFieldName('މުޙައްމަދު '.repeat(20))
  assert.ok(dm.validMergeFieldName(longThaana))
  assert.ok(Array.from(longThaana).length <= 60)
})

test('suggestFieldOptions detects ISO dates, currency, percent, and RTL dir=ltr tokens', () => {
  // ISO date adapts format to docDir
  assert.deepEqual(mf.suggestFieldOptions('2026-01-15', 'rtl'), {
    field: 'date',
    format: 'date:dv',
    sample: '2026-01-15',
  })
  assert.deepEqual(mf.suggestFieldOptions('2026-01-15', 'ltr'), {
    field: 'date',
    format: 'date:long',
    sample: '2026-01-15',
  })
  assert.deepEqual(mf.suggestFieldOptions('2026-01-15T10:30:00Z', 'rtl'), {
    field: 'date',
    format: 'date:dv',
    sample: '2026-01-15T10:30:00Z',
  })

  // Currency detects code and sets dir=ltr in RTL documents
  assert.deepEqual(mf.suggestFieldOptions('MVR 1,500.00', 'rtl'), {
    field: 'amount',
    format: 'currency:MVR',
    dir: 'ltr',
    sample: 'MVR 1,500.00',
  })
  assert.deepEqual(mf.suggestFieldOptions('USD 42.50', 'ltr'), {
    field: 'amount',
    format: 'currency:USD',
    sample: 'USD 42.50',
  })
  assert.deepEqual(mf.suggestFieldOptions('1,500.00 MVR', 'rtl'), {
    field: 'amount',
    format: 'currency:MVR',
    dir: 'ltr',
    sample: '1,500.00 MVR',
  })

  // Percent
  assert.deepEqual(mf.suggestFieldOptions('12.5%', 'rtl'), {
    field: '12_5',
    format: 'percent',
    dir: 'ltr',
    sample: '12.5%',
  })

  // Numeric, code, ID, email tokens get dir=ltr inside RTL documents only
  assert.deepEqual(mf.suggestFieldOptions('INV-2026-001', 'rtl'), {
    field: 'inv_2026_001',
    dir: 'ltr',
    sample: 'INV-2026-001',
  })
  assert.deepEqual(mf.suggestFieldOptions('A123456', 'rtl'), {
    field: 'a123456',
    dir: 'ltr',
    sample: 'A123456',
  })
  assert.deepEqual(mf.suggestFieldOptions('ali@example.com', 'rtl'), {
    field: 'email',
    dir: 'ltr',
    sample: 'ali@example.com',
  })
  assert.deepEqual(mf.suggestFieldOptions('+960 777-1234', 'rtl'), {
    field: '960_777_1234',
    dir: 'ltr',
    sample: '+960 777-1234',
  })
  assert.deepEqual(mf.suggestFieldOptions('INV-2026-001', 'ltr'), {
    field: 'inv_2026_001',
    sample: 'INV-2026-001',
  })

  // Thaana phrase in RTL document stays RTL (no dir override)
  assert.deepEqual(mf.suggestFieldOptions('މުޙައްމަދު ޢަލީ', 'rtl'), {
    field: 'މުޙައްމަދު_ޢަލީ',
    sample: 'މުޙައްމަދު ޢަލީ',
  })

  // Long selections omit sample (> 60 chars)
  const longText = 'A'.repeat(65)
  const longOpts = mf.suggestFieldOptions(longText, 'ltr')
  assert.equal(longOpts.sample, undefined)
})

test('replaceSelectionWithMergeField inserts canonical token and positions caret after }}', () => {
  const src = 'Dear Ahmed Ali, total is MVR 1,500.00.\n'
  const r1 = mf.replaceSelectionWithMergeField(src, 5, 14, 'recipient_name', {
    sample: 'Ahmed Ali',
  })
  assert.equal(r1.token, '{{recipient_name | sample="Ahmed Ali"}}')
  assert.equal(r1.text, 'Dear {{recipient_name | sample="Ahmed Ali"}}, total is MVR 1,500.00.\n')
  assert.equal(r1.caret, 5 + r1.token.length)
  assert.equal(r1.text.slice(r1.caret, r1.caret + 1), ',')

  // Currency with format, dir, default, and reversed selection bounds
  const r2 = mf.replaceSelectionWithMergeField('Total: MVR 1,500.00', 19, 7, 'amount', {
    format: 'currency:mvr',
    dir: 'ltr',
    default: 'MVR 0.00',
  })
  assert.equal(r2.token, '{{amount | currency:MVR | dir=ltr | default="MVR 0.00"}}')
  assert.equal(r2.text, 'Total: {{amount | currency:MVR | dir=ltr | default="MVR 0.00"}}')
  assert.equal(r2.caret, r2.text.length)

  // Empty selection inserts at cursor
  const r3 = mf.replaceSelectionWithMergeField('ސަލާމް ', 7, 7, 'ނަން')
  assert.equal(r3.token, '{{ނަން}}')
  assert.equal(r3.text, 'ސަލާމް {{ނަން}}')
  assert.equal(r3.caret, r3.text.length)
})

test('detectMergeTrigger handles active triggers, Thaana queries, escaped braces, closed tokens, modifiers, and newlines', () => {
  assert.deepEqual(mf.detectMergeTrigger('Hello {{rec', 11), {
    active: true,
    from: 6,
    query: 'rec',
  })
  assert.deepEqual(mf.detectMergeTrigger('Hello {{', 8), {
    active: true,
    from: 6,
    query: '',
  })
  assert.deepEqual(mf.detectMergeTrigger('Hello {{ rec', 12), {
    active: true,
    from: 6,
    query: 'rec',
  })
  assert.deepEqual(mf.detectMergeTrigger('ސަލާމް {{ނަން', 13), {
    active: true,
    from: 7,
    query: 'ނަން',
  })
  // Inside already-closed token (e.g. auto-closed {{}})
  assert.deepEqual(mf.detectMergeTrigger('Hello {{rec}}', 11), {
    active: true,
    from: 6,
    query: 'rec',
  })
  // Second token after a closed token on the same line
  assert.deepEqual(mf.detectMergeTrigger('Hi {{a}} and {{b', 16), {
    active: true,
    from: 13,
    query: 'b',
  })
  // Triple opening brace {{{query -> literal { followed by {{query
  assert.deepEqual(mf.detectMergeTrigger('{{{rec', 6), {
    active: true,
    from: 1,
    query: 'rec',
  })
  // Even backslashes before {{ are NOT escaped
  assert.deepEqual(mf.detectMergeTrigger('\\\\{{rec', 7), {
    active: true,
    from: 2,
    query: 'rec',
  })

  // Non-triggers
  assert.equal(mf.detectMergeTrigger('Hello \\{{rec', 12), null)
  assert.equal(mf.detectMergeTrigger('Hello \\\\\\{{rec', 14), null)
  assert.equal(mf.detectMergeTrigger('Hello {{rec}}', 13), null)
  assert.equal(mf.detectMergeTrigger('Hello {{rec}} world', 19), null)
  assert.equal(mf.detectMergeTrigger('Hello {{rec\nmore', 16), null)
  assert.equal(mf.detectMergeTrigger('Hello {{rec | date', 18), null)
  assert.equal(mf.detectMergeTrigger('Hello {rec', 10), null)
  assert.equal(mf.detectMergeTrigger('Hello {{a{b', 11), null)
  assert.equal(mf.detectMergeTrigger('{', 1), null)
  assert.equal(mf.detectMergeTrigger('Hello {{rec', 99), null)
})

test('applyMergeCompletion replaces trigger range and consumes immediate closing }}', () => {
  const c1 = mf.applyMergeCompletion('Hello {{rec', 6, 11, 'recipient_name')
  assert.deepEqual(c1, {
    text: 'Hello {{recipient_name}}',
    caret: 24,
  })

  const c2 = mf.applyMergeCompletion('Hello {{rec}}!', 6, 11, 'recipient_name')
  assert.deepEqual(c2, {
    text: 'Hello {{recipient_name}}!',
    caret: 24,
  })

  const c3 = mf.applyMergeCompletion('ސަލާމް {{ނ}}!', 7, 10, 'ނަން')
  assert.deepEqual(c3, {
    text: 'ސަލާމް {{ނަން}}!',
    caret: 15,
  })

  const c4 = mf.applyMergeCompletion('{{', 0, 2, 'amount')
  assert.deepEqual(c4, {
    text: '{{amount}}',
    caret: 10,
  })
})

test('extractDraftMergeFields scans plain drafts and rich layout headers/footers/watermarks', () => {
  // Works on plain Markdown drafts with no layoutJSON
  const plain = mf.extractDraftMergeFields('Dear {{recipient_name}}, due {{due_date | date:long}}.\n')
  assert.deepEqual(
    plain.map((f) => ({ name: f.name, format: f.format, count: f.count, locations: f.locations })),
    [
      { name: 'recipient_name', format: undefined, count: 1, locations: ['body'] },
      { name: 'due_date', format: 'date:long', count: 1, locations: ['body'] },
    ],
  )

  // Works with rich layoutJSON including headers, footers, watermark, and Thaana fields
  const layoutJSON = JSON.stringify({
    dialect: 2,
    headers: { default: { start: 'Ref: {{ref_no | dir=ltr}}' } },
    footers: { default: { center: '{{organization}}' } },
    watermark: { text: 'COPY {{recipient_id}}' },
  })
  const rich = mf.extractDraftMergeFields('އައްސަލާމް ޢަލައިކުމް {{ނަން}} — {{ref_no}}.\n', layoutJSON, 'rtl')
  const byName = Object.fromEntries(rich.map((f) => [f.name, f]))
  assert.deepEqual(byName['ނަން'].locations, ['body'])
  assert.deepEqual(byName['ref_no'].locations, ['body', 'header:default'])
  assert.equal(byName['ref_no'].count, 2)
  assert.equal(byName['ref_no'].dir, 'ltr')
  assert.deepEqual(byName['organization'].locations, ['footer:default'])
  assert.deepEqual(byName['recipient_id'].locations, ['watermark'])
})

test('previewFilenamePattern matches Go mailmerge.RenderFilename sanitization rules', () => {
  // Case-insensitive & normalized placeholder lookup + extension dedup
  assert.equal(
    mf.previewFilenamePattern(
      '{{invoiceno}}_{{ClientName}}.pdf',
      { InvoiceNo: 'INV-001', ClientName: 'Ahmed Ali' },
      'invoice',
      0,
      'pdf',
    ),
    'INV-001_Ahmed Ali.pdf',
  )
  assert.equal(
    mf.previewFilenamePattern(
      '{{client_name}}-{{invoice no}}',
      { 'Client Name': 'Aishath', InvoiceNo: '42' },
      'doc',
      0,
      '.docx',
    ),
    'Aishath-42.docx',
  )

  // Path traversal stripping
  assert.equal(
    mf.previewFilenamePattern('{{Path}}', { Path: '../../etc/passwd' }, 'invoice', 0, '.pdf'),
    'etc_passwd.pdf',
  )
  assert.equal(
    mf.previewFilenamePattern('{{Path}}', { Path: '..\\..\\Windows\\System32' }, 'invoice', 0, '.pdf'),
    'Windows_System32.pdf',
  )
  assert.equal(
    mf.previewFilenamePattern('{{Path}}', { Path: '../../../' }, 'invoice', 0, '.pdf'),
    'invoice-001.pdf',
  )
  assert.equal(
    mf.previewFilenamePattern('{{Path}}', { Path: '...' }, 'invoice', 0, '.pdf'),
    'invoice-001.pdf',
  )
  assert.equal(
    mf.previewFilenamePattern('{{Path}}', { Path: '  ..hidden..  ' }, 'invoice', 0, '.pdf'),
    'hidden.pdf',
  )

  // Forbidden chars, control chars, null bytes
  const dirty = 'A/B\\C:D*E?F"G<H>I|J\x00K\nL\tM'
  assert.equal(
    mf.previewFilenamePattern('{{X}}', { X: dirty }, 'doc', 0, '.pdf'),
    'A_B_C_D_E_F_G_H_I_J_K_L_M.pdf',
  )

  // Windows reserved names neutralized
  for (const res of ['CON', 'con', 'PRN', 'AUX', 'NUL', 'COM1', 'COM9', 'LPT1', 'LPT9', 'CON.txt']) {
    const out = mf.previewFilenamePattern('{{X}}', { X: res }, 'doc', 0, '.pdf')
    assert.ok(out.startsWith('_'), `expected reserved name ${res} to be prefixed: ${out}`)
    assert.ok(out.endsWith('.pdf'))
  }

  // Thaana filenames preserved cleanly & UTF-8 byte-safe truncation
  assert.equal(
    mf.previewFilenamePattern('{{Title}}-{{No}}', { Title: 'އިންވޮއިސް', No: '001' }, 'doc', 0, '.pdf'),
    'އިންވޮއިސް-001.pdf',
  )
  const hugeThaana = 'އ'.repeat(200)
  const truncated = mf.previewFilenamePattern('{{Title}}', { Title: hugeThaana }, 'doc', 0, '.pdf')
  assert.ok(truncated.endsWith('.pdf'))
  const base = truncated.slice(0, -4)
  assert.ok(Array.from(base).length <= 120)
  assert.ok(Buffer.byteLength(base, 'utf8') <= 240)

  // Empty pattern / empty values fall back to fallbackBase + 1-based zero-padded index
  assert.equal(mf.previewFilenamePattern('', {}, 'Letter', 0, 'pdf'), 'Letter-001.pdf')
  assert.equal(mf.previewFilenamePattern('{{missing}}', {}, 'Letter', 9, '.pdf'), 'Letter-010.pdf')
  assert.equal(mf.previewFilenamePattern('', {}, '...', -2, '.pdf'), 'document-001.pdf')

  // Prototype pollution safety
  assert.equal(
    mf.previewFilenamePattern('{{toString}}', {}, 'safe', 0, '.pdf'),
    'safe-001.pdf',
  )

  // Unicode format / bidi-override characters (\p{Cf}, e.g. U+202E RLO) stripped
  assert.equal(
    mf.previewFilenamePattern('{{X}}', { X: 'invoice\u202Efdp.exe' }, 'doc', 0, '.pdf'),
    'invoicefdp.exe.pdf',
  )
  assert.equal(
    mf.previewFilenamePattern('{{X}}', { X: '\u202E\u202C\u2066\u2069\u200B\uFEFF' }, 'letter', 0, '.pdf'),
    'letter-001.pdf',
  )
  // Cannot smuggle path traversal or Windows reserved names with bidi/format chars
  assert.equal(
    mf.previewFilenamePattern('{{X}}', { X: '.\u202E./etc/passwd' }, 'doc', 0, '.pdf'),
    'etc_passwd.pdf',
  )
  assert.equal(
    mf.previewFilenamePattern('{{X}}', { X: 'CO\u202EN' }, 'doc', 0, '.pdf'),
    '_CON.pdf',
  )
  // Extension also strips \p{Cf}
  assert.equal(
    mf.previewFilenamePattern('{{X}}', { X: 'report' }, 'doc', 0, '.\u202Epdf'),
    'report.pdf',
  )
})
