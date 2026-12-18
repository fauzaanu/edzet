// Run from the repository root with a disposable dependency prefix. See README.md.
import { createRequire } from 'node:module'
import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs'
import { join, resolve, basename } from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'
import { createHash } from 'node:crypto'

const dir = fileURLToPath(new URL('.', import.meta.url))
const output = resolve(dir, '../_bench')
mkdirSync(output, { recursive: true })
const deps = resolve(process.argv[2])
const engine = process.argv[3] ?? 'chromium'
const smoke = process.argv.includes('--smoke')
const filter = process.argv.find(s => s.startsWith('--only='))?.slice(7)
process.env.PLAYWRIGHT_BROWSERS_PATH = join(deps, 'browsers')
const { [engine]: browserType } = createRequire(join(deps, 'package.json'))('playwright')
const frontend = createRequire(resolve('frontend/package.json'))
const { build } = frontend('esbuild')
const { compile } = frontend('svelte/compiler')
const sheet = resolve('frontend/src/lib/spreadsheets')
const base = '8893c3fd885834bcd5e2580471a06e12c068b431'
const current = 'b1d394638ae1f06445a1e74c045b53ba25b5ded9'
const read = f => readFileSync(f, 'utf8')
const fromGit = (revision, name) => execFileSync('git', ['show', revision + ':frontend/src/lib/spreadsheets/' + name], { encoding: 'utf8' })

async function bundle(adapter, legacy) {
  const files = {}
  const code = await build({
    stdin: { contents: `import {start} from './${adapter}.mjs'; import {chartData} from './chart'; window.adapter = {start, chartData}`, resolveDir: dir },
    bundle: true, write: false, minify: true, legalComments: 'none', conditions: ['browser'],
    nodePaths: [resolve('frontend/node_modules'), join(deps, 'node_modules')],
    plugins: [{ name: 'edzet', setup(build) {
      build.onResolve({ filter: /^\.\/(chart|ChartView\.svelte)$/ }, args => ({
        path: join(sheet, args.path === './chart' ? 'chart.ts' : 'ChartView.svelte'),
      }))
      build.onLoad({ filter: /\.(svelte|ts)$/ }, args => {
        const name = basename(args.path)
        const source = args.path.startsWith(sheet + '/') ? fromGit(legacy ? base : current, name) : read(args.path)
        files[name] = createHash('sha256').update(source).digest('hex').slice(0, 12)
        if (name.endsWith('.ts')) return { contents: source, loader: 'ts' }
        return { contents: compile(source, { filename: args.path, css: 'injected', generate: 'client', dev: false }).js.code }
      })
    } }],
  })
  const js = code.outputFiles[0].text
  return { js, files, bytes: Buffer.byteLength(js), gzip: gzipSync(js).length }
}

function setup({ kind, renderer, legacy }) {
  const rows = 10000
  const values = Array.from({ length: rows + 1 }, (_, r) => Array.from({ length: 5 }, (_, c) => {
    if (r === 0) return { kind: 'text', text: ['Day', 'North', 'South', 'East', 'އަދަދު'][c] }
    if (c === 0) return { kind: 'text', text: r === 1 ? 'މާލެ' : String(r) }
    const num = r === rows && c === 4 ? 900 : Math.round(75 * c + 45 * Math.sin(r / 130 + c) + (r % 13))
    return { kind: 'number', num }
  }))
  const target = document.querySelector('#target')
  const range = { start: { row: 0, col: 0 }, end: { row: rows, col: 4 } }
  const source = () => window.adapter.chartData(range, (r, c) => values[r][c], 'auto', kind)
  const frame = () => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))
  let view
  async function timed(fn) {
    const t = performance.now()
    await fn()
    target.getBoundingClientRect()
    const work = performance.now() - t
    await frame()
    return [work, performance.now() - t]
  }
  window.bench = {
    async open() {
      values[5000][3].num = 225
      return timed(async () => {
        const input = source()
        if (input.labels.length !== (legacy ? 200 : rows) || (!legacy && input.series[3].values.at(-1) !== 900)) throw Error('Wrong source extent')
        view = await window.adapter.start(target, legacy && kind === 'column' ? 'bar' : kind, input, renderer)
      })
    },
    async edit() { values[5000][3].num = 650; return timed(() => view.edit(source())) },
    async brush() { return timed(() => view.brush()) },
    selection() { return view.selection() },
    async close() {
      await view.dispose()
      view = null
      target.replaceChildren()
      if (target.childElementCount) throw Error('Orphan DOM')
    },
    stats() {
      const backing = [...target.querySelectorAll('canvas')].reduce((n, c) => n + c.width * c.height * 4, 0)
      return { elements: target.querySelectorAll('*').length, backing }
    },
  }
}

async function measure(browser, name, kind, bundle) {
  const { js, ...sizes } = bundle
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 })
  const errors = []
  page.on('pageerror', e => errors.push(e.message))
  await page.route('**/*', route => route.abort())
  await page.setContent('<div class="app" style="color-scheme:light"><div id="target" style="width:840px;margin:36px auto"></div></div>')
  await page.addStyleTag({ path: 'frontend/src/app.css' })
  await page.addScriptTag({ content: js })
  await page.evaluate(setup, { kind, renderer: name.endsWith('svg') ? 'svg' : 'canvas', legacy: name === 'legacy' })
  const cdp = engine === 'chromium' ? await page.context().newCDPSession(page) : null
  async function heap() {
    if (!cdp) return null
    // Vega queues scene disposal work. Drain two frames before forcing GC.
    if (name === 'vega') await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))))
    await cdp.send('HeapProfiler.collectGarbage')
    return (await cdp.send('Runtime.getHeapUsage')).usedSize
  }
  const key = [engine, name, kind].join('-')
  const first = await page.evaluate(() => window.bench.open())
  const stats = await page.evaluate(() => window.bench.stats())
  if (name === 'vega') {
    const box = await page.locator('#target canvas').boundingBox()
    await page.mouse.move(box.x + 170, box.y + 50)
    await page.mouse.down()
    await page.mouse.move(box.x + 440, box.y + 50, { steps: 8 })
    await page.mouse.up()
    const [a, b] = await page.evaluate(() => window.bench.selection())
    if (Math.abs(b - a) < 250) throw Error('Brush did not respond to drag')
  }
  await page.locator('#target').screenshot({ path: join(output, key + '.png'), scale: 'css' })
  await page.evaluate(() => window.bench.close())
  const samples = []
  async function cycle() {
    return page.evaluate(async brush => {
      const open = await window.bench.open()
      const edit = await window.bench.edit()
      const drag = brush ? await window.bench.brush() : null
      await window.bench.close()
      return { open, edit, drag }
    }, name === 'vega')
  }
  for (let i = 0; i < (smoke ? 0 : 3); i++) await cycle()
  const before = await heap()
  await page.evaluate(() => window.bench.open())
  const active = await heap()
  await page.evaluate(() => window.bench.close())
  for (let i = 0; i < (smoke ? 1 : 30); i++) samples.push(await cycle())
  if (!smoke) {
    for (let i = 0; i < 19; i++) await page.evaluate(async () => {
      await window.bench.open()
      await window.bench.close()
    })
  }
  const after = await heap()
  if (errors.length) throw Error(errors[0])
  const data = { key, browser: browser.version(), ...sizes, ...stats, first, before, active, after, samples }
  if (!smoke) writeFileSync(join(output, key + '.json'), JSON.stringify(data, null, 2))
  console.log(key, 'first', first, 'elements', stats.elements, 'cycles', samples.length)
  await page.close()
}

const executablePath = process.argv.find(s => s.startsWith('--browser='))?.slice(10)
const browser = await browserType.launch({ headless: true, executablePath })
try {
  for (const name of ['legacy', 'corrected', 'canvas', 'echarts-canvas', 'echarts-svg', 'vega']) {
    if (filter && !filter.split(',').includes(name)) continue
    const adapter = ['legacy','corrected'].includes(name) ? 'native' : name.split('-')[0]
    const code = await bundle(adapter, name === 'legacy')
    for (const kind of (name === 'vega' ? ['line'] : ['line', 'column'])) await measure(browser, name, kind, code)
  }
} finally {
  await browser.close()
}
