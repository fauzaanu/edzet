import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import test from 'node:test'
import { androidColor, androidFiles, syncAndroid } from '../scripts/sync-android-ui.mjs'
import { compare, lintSource } from '../scripts/lint-design-system.mjs'

const sheet = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8')
const css = source => lintSource('src/test.css', source)
const rules = findings => findings.map(f => f.rule).sort()
const template = source => rules(lintSource('src/Test.svelte', source))

for (const [rule, bad, good] of [
  ['color', 'color: #abc', 'color: var(--ink)'],
  ['color', 'background: linear-gradient(#ff0088aa, transparent)', 'background: var(--surface)'],
  ['color', 'border: 1px solid RGB(0 0 0 / 10%)', 'border: 1px solid var(--line)'],
  ['color', '--custom: hsl(10, 30%, 20%)', 'fill: url(#abc)'],
  ['type', 'font-size: 12px', 'font-size: var(--fs-12)'],
  ['type', 'font: 600 .9rem/1.4 system-ui', 'font: 500 var(--fs-12)/18px var(--ui-font)'],
  ['radius', 'border-radius: 8px', 'border-radius: var(--r-card)'],
  ['radius', 'border-start-end-radius: 20%', 'border-start-end-radius: 0'],
  ['shadow', 'box-shadow: 0 1px 2px var(--ink)', 'box-shadow: var(--raise-1)'],
  ['layer', 'z-index: -2', 'z-index: var(--ui-popup-layer)'],
  ['logical', 'left: 0', 'inset-inline-start: 0'],
  ['logical', 'right: 4px', 'inset-inline-end: 4px'],
  ['logical', 'margin-left: 1rem', 'margin-inline-start: 1rem'],
  ['logical', 'padding-right: 0', 'padding-inline-end: 0'],
  ['logical', 'border-left-color: currentColor', 'border-inline-start-color: currentColor'],
  ['logical', 'text-align: right', 'text-align: end'],
]) {
  test(rule + ' · ' + bad, () => {
    assert.deepEqual(rules(css('.x { ' + bad + ' }')), [rule])
    assert.deepEqual(rules(css('.x { ' + good + ' }')), [])
  })
}

test('Svelte markup, snippets and control flow use shared primitives', () => {
  assert.deepEqual(template('{#snippet form()}<select />{/snippet}{#if open}<dialog />{/if}'), ['control', 'select'])
  assert.deepEqual(template('<div class="segmented"><button>A</button></div>'), ['control', 'segments'])
  assert.deepEqual(template('<div role="radiogroup"><button role="radio">Yes</button></div>'), ['control', 'segments'])
  assert.deepEqual(template('<div class="outer-card"><div><Card /></div></div>'), ['cards'])
  assert.deepEqual(rules(css('.card > .item-card { border: 1px solid var(--line) }')), ['cards'])
  assert.deepEqual(template('<Modal><Select/><SegmentedControl/><div class="card"><h2 class="card-title">Title</h2></div></Modal>'), [])
  assert.deepEqual(rules(lintSource('src/lib/ui/Select.svelte', '<select />')), ['select'])
  assert.deepEqual(lintSource('src/lib/components/Modal.svelte', '<dialog />'), [])
})

test('directional accent borders >= 2px are banned while 1px structural seams and markdown blockquotes are allowed', () => {
  assert.deepEqual(rules(css('.card { border-inline-start: 3px solid var(--accent-solid) }')), ['accent-border'])
  assert.deepEqual(rules(css('.banner { border-top: 2px solid var(--line) }')), ['accent-border'])
  assert.deepEqual(rules(css('.tab { border-bottom: 2px solid var(--accent) }')), ['accent-border'])
  assert.deepEqual(rules(css('.row { border-left: 4px solid var(--accent) }')), ['accent-border', 'logical'])
  assert.deepEqual(rules(css('.panel { border-inline-start: 1px solid var(--line); border-block-end: 1px solid var(--line) }')), [])
  assert.deepEqual(rules(css('.markdown-content blockquote { border-inline-start: 3px solid var(--field-line) }')), [])
})

test('icon actions require accessible names, including conditional icons', () => {
  for (const icon of ['<X/>', '<svg><title>Copy</title></svg>', '{#if ok}<Check />{:else}<X />{/if}', '<span aria-hidden="true">Copy</span>']) {
    assert.deepEqual(template('<button title="Copy">' + icon + '</button>'), ['control', 'label'])
  }
  assert.deepEqual(template('<IconButton label=" "><Plus /></IconButton>'), ['label'])
  assert.deepEqual(template('<Button><Copy/>ލިޔުން</Button><Button aria-labelledby="id"><X/></Button><Button aria-label={t("close")}><X /></Button>'), [])
})

test('status uses words or icons, never colored dots', () => {
  assert.deepEqual(template('<span class="status-dot"></span><StatusDot/><span>🟢</span>'), ['dot', 'dot', 'dot'])
  assert.deepEqual(rules(css('.status-dot { background: var(--success) }')), ['dot'])
  assert.deepEqual(rules(css('.online::before { border-radius: 50%; background: var(--success) }')), ['dot', 'radius'])
  assert.deepEqual(template('<Badge tone="success">Saved</Badge>'), [])
})

test('keyboard cues preserve forced colors, resets and tints', () => {
  assert.deepEqual(rules(css(':focus { outline: solid } .x:focus-visible { box-shadow: var(--ring) }')), ['focus', 'focus', 'shadow'])
  assert.deepEqual(rules(css('.x:focus-within { box-shadow: 0 0 0 2px var(--ink) }')), ['focus', 'shadow'])
  assert.deepEqual(rules(css(':focus { outline: none; box-shadow: none; background: var(--selection) } @media (forced-colors: active) { :focus-visible { outline: 2px solid Highlight } }')), [])
})

test('scroll traps are order independent and scoped to one selector and media context', () => {
  assert.deepEqual(rules(css('.x { overflow-y: auto; max-block-size: 10rem } .x { display: grid }')), ['scroll'])
  assert.deepEqual(rules(css('.x { max-height: 10rem; overflow: hidden auto; display: grid }')), ['scroll'])
  assert.deepEqual(rules(css('.x { overflow: auto; max-block-size: 10rem } .x > div { display: grid } @media print { .x { display: grid } }')), [])
})

test('styles, directives and SVG attributes are checked independently of scripts', () => {
  assert.deepEqual(template('<script>const s = "<dialog>#fff"</script><!-- <select> --><svg fill="#fff"></svg>'), ['color'])
  assert.deepEqual(template('<div style="color: #fff; padding-right: {x}px" style:left={x} style:font-size="14px"></div>'), ['color', 'logical', 'logical', 'type'])
  assert.deepEqual(lintSource('src/Test.svelte', '<p>Edzet</p>\n<style>\n.x { color: #fff }\n</style>')[0].line, 3)
  assert.deepEqual(rules(lintSource('src/app.css', '.app { --ink: #fff; color: #fff; left: 0 }')), ['color', 'logical'])
})

test('exceptions are scoped to the next node and require a rationale', () => {
  assert.deepEqual(rules(css('.x { /* ui-ignore logical -- physical pointer coordinate */ left: 0; right: 0 }')), ['logical'])
  assert.deepEqual(template('<!-- ui-ignore select -- embedded native preview --><select/><select/>'), ['select'])
  assert.deepEqual(template('<!-- ui-ignore select -- --><select/>'), ['select'])
  assert.deepEqual(rules(css('.x { /* ui-ignore logical -- coordinates */ color: #aaa }')), ['color'])
})

test('the ratchet accounts for file, selector, value, multiplicity and stale entries', () => {
  const old = '.x { color: #fff }'
  const baseline = { 'src/test.css': [css(old)[0].key] }
  assert.deepEqual(compare(css('\n' + old), baseline), { added: [], stale: 0 })
  assert.equal(compare(css(old + old), baseline).added.length, 1)
  assert.equal(compare(css('.x { color: #000 }'), baseline).added.length, 1)
  assert.equal(compare(css('.y { color: #fff }'), baseline).added.length, 1)
  assert.equal(compare(lintSource('src/new.css', old), baseline).added.length, 1)
  assert.equal(compare([], baseline).stale, 1)
})

test('native resources follow the desktop palette, opacity, type and shared chat contract', () => {
  const files = androidFiles(sheet.replace('--ui-spacing: 8px', '--ui-spacing: 9px'), { title: 'Chat options' })
  assert.equal(androidColor('rgb(16 24 40 / 5.5%)'), '#0e101828')
  assert.equal(androidColor('#fff'), '#ffffff')
  assert.throws(() => androidColor('red'), /Unsupported/)
  const tree = readFileSync(new URL('../src/lib/components/DocumentTree.svelte', import.meta.url), 'utf8')
  assert.match(tree, /\.active > \.project-head \{ background: var\(--tree-active\); \}/)
  assert.match(files['res/values/colors.xml'], /name="tree_active"/)
  assert.match(files['res/values/colors.xml'], /name="active_project"/)
  assert.match(files['res/values/colors.xml'], /name="focus_ring">@color\/accent/)
  assert.match(files['res/values/colors.xml'], /name="on_accent">#ffffff/)
  assert.match(files['res/values-night/colors.xml'], /name="on_accent">#04120b/)
  assert.match(files['java/com/edzet/remote/EdzetUi.kt'], /UI_SPACING = 9/)
  for (const metric of ['FS_10 = 10f', 'FS_BADGE = 10.5f', 'FS_11_5 = 11.5f', 'FS_12_5 = 12.5f', 'FS_16 = 16f', 'FS_20 = 20f']) {
    assert.ok(files['java/com/edzet/remote/EdzetUi.kt'].includes(metric))
  }
  assert.match(files['java/com/edzet/remote/EdzetUi.kt'], /title = "Chat options"/)
  syncAndroid()
})

test('native view factories consume the same color and type tokens', () => {
  const native = source => rules(lintSource('ui/Sample.kt', source))
  assert.deepEqual(native('textSize = 13.5f\nsetTextColor(0xff123456.toInt())'), ['color', 'type'])
  assert.deepEqual(native('textSize = EdzetUi.FS_CONTROL\nsetTextColor(p.ink)'), [])
  assert.deepEqual(native('// ui-ignore color -- imported artwork\nsetTextColor(Color.parseColor("#abc"))'), [])
})

test('plain indicators are distinguished from chart marks and round action containers', () => {
  assert.deepEqual(template('<span class="dot"></span>'), ['dot'])
  assert.deepEqual(template('<svg><circle class="chart-dot"/></svg><div class="controls dot"><Button>Open</Button></div>'), [])
  assert.deepEqual(rules(css('.dot-sig { fill: var(--ink) } .chart-dot { fill: var(--accent) }')), [])
})

test('Svelte 5 class expressions, inline styles and forwarded attributes', () => {
  assert.deepEqual(template('<span class={["x", ok && "status-dot"]}></span>'), ['dot'])
  assert.deepEqual(template('<span class={{dot: ok}}></span>'), ['dot'])
  assert.deepEqual(template('<div class={[active ? "segments" : other]}></div>'), ['segments'])
  assert.deepEqual(template('<div class={{"outer-card": ok}}><div class={"ca" + "rd"}></div></div>'), ['cards'])
  assert.deepEqual(template('<Button {...props}><Icon /></Button>'), [])
  assert.deepEqual(template('<div style={ok ? "color:red" : "font-size:17px"}></div>'), ['color', 'type'])
  assert.deepEqual(template('<div style={{"font-size":"19px",color:"black"}}></div>'), ['color', 'type'])
  assert.deepEqual(template('<div style={ok && "color:" + "#abc"}></div>'), ['color'])
  assert.deepEqual(template('<div style={ok ? "color:red" : false}></div>'), ['color'])
  assert.deepEqual(template('<div style="color: {ok ? \'red\' : \'var(--ink)\'}"></div>'), ['color'])
  assert.deepEqual(template('<div style:font-size={ok ? "var(--fs-12)" : "var(--fs-13)"}></div>'), [])
})

test('only tokens for the correct role are accepted, including compound values', () => {
  assert.deepEqual(rules(css('.x { --sz: 19px; --z: 9999; font-size: var(--sz); z-index: var(--z); border-radius: var(--fs-11); box-shadow: var(--custom) }')),
    ['layer', 'radius', 'shadow', 'type'])
  assert.deepEqual(rules(css('.x { border-radius: calc(var(--r-control) + 2px); border-radius: var(--r-card) var(--r-card) 0 0; font-size: var(--ui-heading); box-shadow: var(--raise-1), var(--sheen); z-index: var(--z-dialog) }')), [])
  assert.deepEqual(rules(css('.x { border-radius: calc(var(--r-chip) + var(--sz)); font-size: calc(19px) }')), ['radius', 'type'])
})

test('CSS colors include named colors and Color 4 but exclude masks, strings and system colors', () => {
  for (const literal of ['oklch(50% .3 30)', 'oklab(50% 0 0)', 'hwb(90 10% 20%)', 'lab(50 0 0)',
    'lch(70 40 60)', 'color(display-p3 1 0 0)', 'white', 'BLACK', 'rebeccapurple', 'linear-gradient(red, transparent)']) {
    assert.deepEqual(rules(css('.x { background: ' + literal + ' }')), ['color'], literal)
  }
  assert.deepEqual(css('.x { content: "#fff"; mask: linear-gradient(#000, transparent); -webkit-mask: linear-gradient(white,black); font-family: Black; color: var(--red); background: color-mix(in srgb, var(--ink), transparent) }'), [])
  for (const value of ['none', 'normal', 'auto', 'transparent', 'currentColor', 'inherit', 'initial', 'unset', 'revert', 'revert-layer',
    'Canvas', 'CanvasText', 'ButtonText', 'GrayText', 'Highlight', 'HighlightText', 'LinkText', 'Field', 'FieldText']) {
    assert.deepEqual(css('.x { color: ' + value + ' }'), [])
  }
})

test('logical spacing, grid scrolling and outline overrides cannot bypass grouped rules', () => {
  for (const prop of ['padding', 'margin']) {
    assert.deepEqual(rules(css('.x { ' + prop + ': 0 4px 0 12px }')), ['logical'])
    assert.deepEqual(css('.x { ' + prop + ': 0 var(--space-tight) 0 var(--space-tight) }'), [])
  }
  for (const overflow of ['overflow-y: scroll', 'overflow-block: auto', 'overflow-block: scroll']) {
    assert.deepEqual(rules(css('.a, :is(.b, .c) { display: grid } .a { max-block-size: 10rem; ' + overflow + ' }')), ['scroll'])
  }
  assert.deepEqual(rules(css('.x { outline-style: solid } .x:focus { outline-width: 2px }')), ['focus'])
  assert.deepEqual(rules(css('@media not (forced-colors: active) { .x:focus { outline: solid } }')), ['focus'])
})

test('Kotlin scanner preserves URL strings and offsets while ignoring nested comments', () => {
  const findings = lintSource('Sample.kt', [
    '/* 0xFF123456L', ' /* textSize = 12f */ */',
    'val url = "https://example.test"; val color = 0xFF123456L.toInt()',
    'val tint = 0xFF_12_34_56u // textSize = 22f',
    'val raw = """https://example.test"""; textSize = 13f',
    '/* textSize = 12f */ val dark = 0xFF112233UL',
  ].join('\n'))
  assert.deepEqual(findings.map(f => [f.rule, f.line]), [['color', 3], ['color', 4], ['type', 5], ['color', 6]])
})

test('generator rejects unsupported colors, aliases, measurements, scales and Kotlin constants', () => {
  for (const [from, to, error] of [
    ['--frame:', '--missing:', /Missing Edzet token --frame/],
    ['--ui-spacing: 8px', '--ui-spacing: 8.5px', /Unsupported Android metric/],
    ['--ui-scale: 1;', '--ui-scale: 2;', /Expected unit scale/],
    ['--ui-choice-bg: var(--surface)', '--ui-choice-bg: var(--unknown)', /Unmapped Android component color/],
    ['rgb(23 32 48 / 22%)', '#123456', /Expected alpha/],
    ['var(--accent-fill, #087450)', 'rgb(12 34 56 / 42%)', /Expected opaque/],
  ]) assert.throws(() => androidFiles(sheet.replace(from, to), {}), error)
  for (const key of ['not-valid', '3x', 'class', 'when', '_']) {
    assert.throws(() => androidFiles(sheet, { [key]: 'invalid' }), /Invalid Kotlin identifier/)
  }
  for (const value of [{}, [], null, NaN, Infinity]) {
    assert.throws(() => androidFiles(sheet, { key: value }), /Invalid Kotlin value/)
  }
  const generated = androidFiles(sheet.replace('--accent-fill, #087450', '--accent-fill, #ABCDEF').replace('13%, transparent', '13.5%, transparent'),
    { label: 'A\f$B\\foo', checked: true, threshold: 5 })
  assert.match(generated['res/values/colors.xml'], /name="tint">#22ABCDEF/)
  assert.ok(generated['java/com/edzet/remote/EdzetUi.kt'].includes('label = "A\\u000c\\$B\\\\foo"'))
})

// Run the real CLI in an isolated repository. Its scripts resolve packages from
// the parent node_modules and never write into the developer's source tree.
function sandbox(t) {
  const root = mkdtempSync(fileURLToPath(new URL('../node_modules/.ui-test-', import.meta.url)))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  const frontend = join(root, 'frontend')
  const android = join(root, 'android/app/src/main')
  const native = join(android, 'java/com/edzet/remote')
  for (const file of ['scripts/lint-design-system.mjs', 'scripts/sync-android-ui.mjs', 'src/app.css', 'src/lib/ui/chatOptions.json']) {
    mkdirSync(dirname(join(frontend, file)), { recursive: true })
    copyFileSync(new URL('../' + file, import.meta.url), join(frontend, file))
  }
  for (const dir of [native, join(android, 'res/values'), join(android, 'res/values-night')]) mkdirSync(dir, { recursive: true })
  const run = (script, ...args) => spawnSync(process.execPath, ['scripts/' + script + '.mjs', ...args], { cwd: frontend, encoding: 'utf8' })
  const sync = (...args) => run('sync-android-ui', ...args)
  const lint = (...args) => run('lint-design-system', ...args)
  const git = (...args) => execFileSync('git', args, { cwd: root, encoding: 'utf8' }).trim()
  git('init', '-q')
  assert.equal(sync().status, 0)
  return { frontend, native, sync, lint, git }
}

test('sync CLI --check and invalid flags never overwrite drift', t => {
  const { sync, native } = sandbox(t)
  assert.equal(sync('--check').status, 0)
  const generated = join(native, 'EdzetUi.kt')
  writeFileSync(generated, 'drift')
  for (const flag of ['--check', '--unknown']) {
    const result = sync(flag)
    assert.equal(result.status, 1)
    assert.match(result.stderr, flag === '--check' ? /UI drift/ : /Unknown option/)
    assert.equal(readFileSync(generated, 'utf8'), 'drift')
  }
  assert.equal(sync().status, 0)
  assert.equal(sync('--check').status, 0)
})

test('lint CLI checks changed and untracked files, rejects invalid flags and only prunes resolved debt', t => {
  const { git, frontend, native, lint } = sandbox(t)
  const baseline = join(frontend, 'scripts/design-system-baseline.json')
  const file = join(frontend, 'src/test.css')
  const debt = '.x { color: red }'
  const snapshot = JSON.stringify({ 'src/test.css': [css(debt)[0].key] })
  writeFileSync(baseline, snapshot)
  writeFileSync(file, debt)
  git('add', '.')
  const base = git('write-tree')
  const diff = ['--diff', '--base', base]
  assert.equal(lint().status, 0)
  assert.equal(lint('--strict').status, 1)
  assert.equal(lint(...diff, '--strict').status, 0)
  writeFileSync(file, debt + '\n')
  git('add', 'frontend/src/test.css')
  assert.equal(lint(...diff).status, 0)
  assert.equal(lint(...diff, '--strict').status, 1)
  mkdirSync(join(native, 'nested'))
  const screen = join(native, 'nested/Screen.kt')
  writeFileSync(screen, 'textSize = 19f')
  assert.match(lint(...diff).stderr, /Screen.kt:1 \[type\]/)
  assert.equal(lint('--prune').status, 1)
  assert.equal(readFileSync(baseline, 'utf8'), snapshot)
  writeFileSync(screen, 'textSize = EdzetUi.FS_13')
  writeFileSync(file, '.x { color: var(--ink) }')
  assert.equal(lint().status, 1)
  assert.equal(lint('--prune').status, 0)
  assert.deepEqual(JSON.parse(readFileSync(baseline, 'utf8')), {})
  assert.equal(lint(...diff, '--strict').status, 0)
  for (const args of [['--unknown'], ['--base', base], ['--prune', '--strict'], ['--diff', '--prune'], ['--diff', '--base']]) {
    assert.equal(lint(...args).status, 1)
  }
})

test('native form elements belong to shared controls and only the dialog host owns its dialog', () => {
  const markup = '<button>OK</button><input/><textarea></textarea><dialog/>'
  assert.deepEqual(template(markup), Array(4).fill('control'))
  assert.deepEqual(template('<Button>OK</Button><Input/><Textarea/><Modal/><Checkbox/><Radio/><FileInput/><Slider/><ColorInput/>'), [])
  assert.deepEqual(rules(lintSource('src/lib/ui/nested/Action.svelte', markup)), ['control'])
  assert.deepEqual(rules(lintSource('src/lib/components/Modal.svelte', markup)), Array(3).fill('control'))
  assert.deepEqual(template('<!-- ui-ignore control -- imported example --><input/><input/>'), ['control'])
  assert.deepEqual(template('<!-- ui-ignore control -- --><button><X /></button>'), ['control', 'label'])
  assert.deepEqual(template('<script>const raw = "<button>"</script><!-- <input/> -->'), [])
})

test('Android widget checks skip strings, nested comments and only the designated factory paths', () => {
  const root = '../android/app/src/main/java/com/edzet/remote/'
  const widgets = ['Button', 'ImageButton', 'EditText', 'Switch', 'SwitchCompat', 'CheckBox', 'RadioButton',
    'Spinner', 'AlertDialog', 'AlertDialog.Builder', 'MaterialAlertDialogBuilder']
  const controls = widgets.map(name => name + ' (ctx)').join('; ')
  assert.deepEqual(rules(lintSource(root + 'Screen.kt', controls)), widgets.map(() => 'android-control'))
  for (const path of ['StudioUi.kt', 'Palette.kt', 'EdzetUi.kt', 'StudioType.kt', 'ui/sub/Widget.kt']) {
    assert.deepEqual(lintSource(root + path, controls), [])
  }
  const source = [
    '/* outer /* Button(ctx) */ EditText(ctx) */',
    'val text = "Escaped \\"Switch(ctx)\\"" // CheckBox(ctx)',
    'val raw = """ImageButton(ctx)', 'Spinner(ctx)"""',
    'val b = StudioButton(ctx); val c = android.widget.Button /* here */',
    '    (ctx)',
    '// ui-ignore android-control -- demo content', 'val x = Switch(ctx)',
    'val y = EditText(ctx)',
  ].join('\n')
  assert.deepEqual(lintSource(root + 'feature/StudioUi.kt', source).map(f => [f.rule, f.line]),
    [['android-control', 5], ['android-control', 9]])
})

test('explicit paths isolate strict checks, deduplicate aliases and reject unsupported scopes', t => {
  const { frontend, native, lint } = sandbox(t)
  const baseline = join(frontend, 'scripts/design-system-baseline.json')
  const screen = join(native, 'Screen.kt')
  const form = 'src/Form.svelte'
  const markup = '<input/>'
  writeFileSync(join(frontend, form), markup)
  writeFileSync(screen, 'val x = EditText(ctx)')
  writeFileSync(baseline, JSON.stringify({ [form]: [lintSource(form, markup)[0].key] }))
  assert.equal(lint(form).status, 0)
  assert.equal(lint('src/app.css').status, 0)
  const flagged = lint('--strict', form, join(frontend, form), screen)
  assert.equal(flagged.status, 1)
  assert.match(flagged.stderr, /Form.svelte:1 \[control\]/)
  assert.match(flagged.stderr, /Screen.kt:1 \[android-control\]/)
  assert.match(flagged.stdout, /2 files · 2 new/)
  for (const args of [['--strict', 'src/missing.css'], ['--strict', 'scripts/design-system-baseline.json'],
    ['--diff', form], ['--prune', form]]) assert.equal(lint(...args).status, 1)
  writeFileSync(join(native, 'EdzetUi.kt'), 'unrelated drift')
  writeFileSync(baseline, 'unrelated edit')
  assert.equal(lint('--strict', './src/app.css').status, 0)
  assert.equal(readFileSync(baseline, 'utf8'), 'unrelated edit')
})
