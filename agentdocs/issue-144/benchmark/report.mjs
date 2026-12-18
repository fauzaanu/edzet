import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join } from 'node:path'
import { strict as assert } from 'node:assert'

const output = fileURLToPath(new URL('../_bench/', import.meta.url))
const browser = process.argv[2] ?? 'chromium'
const p95 = values => values.sort((a,b) => a-b)[Math.ceil(values.length * 0.95)-1].toFixed(1)
const mib = n => Number((n / (1024 * 1024)).toFixed(2)).toFixed(2)
const kib = n => (n / 1024).toFixed(1)
const delta = (value, baseline) => value == null ? '—' : mib(value - baseline)
let version
let source

console.log('| Adapter | Mark | First | Open | Edit | Brush | Elements | Backing MiB | Active MiB | Retained MiB | JS KiB | Gzip KiB |')
console.log('|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|')
for (const name of ['legacy','corrected','canvas','echarts-canvas','echarts-svg','vega']) {
  for (const kind of name === 'vega' ? ['line'] : ['line','column']) {
    const result = JSON.parse(readFileSync(join(output, [browser,name,kind].join('-') + '.json')))
    version ??= result.browser
    assert.equal(result.browser, version)
    if (name === 'legacy') {
      assert.equal(result.files['ChartView.svelte'], 'b231c58815c1')
      assert.equal(result.files['chart.ts'], '67f08593b137')
    } else {
      assert.equal(result.files['chartRegistry.ts'], '62299fa98213')
      if (name === 'corrected') assert.equal(result.files['ChartView.svelte'], '20fa130392db')
    }
    if (name !== 'legacy') {
      source ??= result.files['chart.ts']
      assert.equal(result.files['chart.ts'], source)
    }
    assert.equal(result.samples.length, 30)
    const time = k => result.samples[0][k] == null ? '—' :
      [0,1].map(i => p95(result.samples.map(s => s[k][i]))).join(' / ')
    console.log('| ' + [
      name, kind, result.first[1].toFixed(1), time('open'), time('edit'), time('drag'),
      result.elements, mib(result.backing), delta(result.active,result.before), delta(result.after,result.before),
      kib(result.bytes), kib(result.gzip),
    ].join(' | ') + ' |')
  }
}
console.log('\nBrowser ' + version + ' · chart.ts SHA-256 prefix ' + source)
