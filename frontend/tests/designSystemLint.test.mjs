import assert from 'node:assert/strict'
import test from 'node:test'
import { compare, lintSource } from '../scripts/lint-design-system.mjs'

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
  assert.deepEqual(template('{#snippet form()}<select />{/snippet}{#if open}<dialog />{/if}'), ['dialog', 'select'])
  assert.deepEqual(template('<div class="segmented"><button>A</button></div>'), ['segments'])
  assert.deepEqual(template('<div role="radiogroup"><button role="radio">Yes</button></div>'), ['segments'])
  assert.deepEqual(template('<div class="outer-card"><div><Card /></div></div>'), ['cards'])
  assert.deepEqual(rules(css('.card > .item-card { border: 1px solid var(--line) }')), ['cards'])
  assert.deepEqual(template('<Modal><Select/><SegmentedControl/><div class="card"><h2 class="card-title">Title</h2></div></Modal>'), [])
  assert.deepEqual(lintSource('src/lib/ui/Select.svelte', '<select />'), [])
  assert.deepEqual(lintSource('src/lib/components/Modal.svelte', '<dialog />'), [])
})

test('icon actions require accessible names, including conditional icons', () => {
  for (const icon of ['<X/>', '<svg><title>Copy</title></svg>', '{#if ok}<Check />{:else}<X />{/if}', '<span aria-hidden="true">Copy</span>']) {
    assert.deepEqual(template('<button title="Copy">' + icon + '</button>'), ['label'])
  }
  assert.deepEqual(template('<IconButton label=" "><Plus /></IconButton>'), ['label'])
  assert.deepEqual(template('<Button><Copy/>ލިޔުން</Button><button aria-labelledby="id"><X/></button><button aria-label={t("close")}><X /></button>'), [])
})

test('status uses words or icons, never colored dots', () => {
  assert.deepEqual(template('<span class="status-dot"></span><StatusDot/><span>🟢</span>'), ['dot', 'dot', 'dot'])
  assert.deepEqual(rules(css('.status-dot { background: var(--success) }')), ['dot'])
  assert.deepEqual(rules(css('.online::before { border-radius: 50%; background: var(--success) }')), ['dot', 'radius'])
  assert.deepEqual(template('<Badge tone="success">Saved</Badge>'), [])
})

test('keyboard cues preserve forced colors, resets and tints', () => {
  assert.deepEqual(rules(css(':focus { outline: solid } .x:focus-visible { box-shadow: var(--ring) }')), ['focus', 'focus'])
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

test('native resources follow the desktop palette, opacity, type and shared chat contract', async () => {
  const { androidColor, androidFiles, syncAndroid } = await import('../scripts/sync-android-ui.mjs')
  const { readFileSync } = await import('node:fs')
  const sheet = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8')
  const files = androidFiles(sheet.replace('--ui-spacing: 8px', '--ui-spacing: 9px'), { title: 'Chat options' })
  assert.equal(androidColor('rgb(16 24 40 / 5.5%)'), '#0e101828')
  assert.equal(androidColor('#fff'), '#ffffff')
  assert.throws(() => androidColor('red'), /Unsupported/)
  assert.match(files['res/values/colors.xml'], /name="on_accent">#ffffff/)
  assert.match(files['res/values-night/colors.xml'], /name="on_accent">#141518/)
  assert.match(files['java/com/edzet/remote/EdzetUi.kt'], /UI_SPACING = 9/)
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
  assert.deepEqual(template('<svg><circle class="chart-dot"/></svg><div class="controls dot"><button>Open</button></div>'), [])
  assert.deepEqual(rules(css('.dot-sig { fill: var(--ink) } .chart-dot { fill: var(--accent) }')), [])
})
