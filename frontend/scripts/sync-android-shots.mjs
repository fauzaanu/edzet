// Run after installing the debug and androidTest APKs on an isolated headless emulator.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync, writeFileSync } from 'node:fs'
import { crc32, inflateSync } from 'node:zlib'

const output = new URL('../catalog/android/', import.meta.url)
const app = 'com.edzet.remote'
const serial = process.env.ANDROID_SERIAL
const adb = (...args) => execFileSync('adb', [...(serial ? ['-s', serial] : ['-e']), ...args], {
  maxBuffer: 16 * 1024 * 1024,
})
const pull = name => adb('exec-out', 'run-as', app, 'cat', `files/catalog-shots/${name}`)

// Bitmap.compress emits non-interlaced 8-bit RGBA PNGs. Verify the chunk checksums
// and the complete pixel stream so a truncated adb transfer can't replace a good shot.
function verifyPng(bytes, name, widthDp) {
  const valid = condition => assert(condition, `Invalid Android PNG: ${name}`)
  valid(bytes.subarray(0, 8).toString('hex') === '89504e470d0a1a0a')
  const chunks = []
  let offset = 8
  let height = 0
  const width = widthDp * 3
  while (offset + 12 <= bytes.length) {
    const length = bytes.readUInt32BE(offset)
    const type = bytes.toString('ascii', offset + 4, offset + 8)
    const end = offset + 8 + length
    valid(end + 4 <= bytes.length)
    valid(crc32(bytes.subarray(offset + 4, end)) === bytes.readUInt32BE(end))
    const data = bytes.subarray(offset + 8, end)
    if (offset === 8) {
      valid(type === 'IHDR' && length === 13 && data.readUInt32BE(0) === width)
      height = data.readUInt32BE(4)
      valid(height > 0 && height <= 16384 && data.subarray(8).toString('hex') === '0806000000')
    }
    if (type === 'IDAT') chunks.push(data)
    if (type === 'IEND') {
      valid(length === 0 && end + 4 === bytes.length && chunks.length > 0)
      const stride = 1 + 4 * width
      const pixels = inflateSync(Buffer.concat(chunks), { maxOutputLength: stride * height })
      valid(pixels.length === stride * height)
      for (let i = 0; i < pixels.length; i += stride) valid(pixels[i] <= 4)
      return
    }
    offset = end + 4
  }
  throw new Error(`Incomplete Android PNG: ${name}`)
}

const result = adb('shell', 'am', 'instrument', '-w', '-e', 'class', `${app}.ComponentCatalogShotsTest`,
  `${app}.test/androidx.test.runner.AndroidJUnitRunner`).toString()
assert.match(result, /^OK \([1-9]\d* tests?\)\s*$/m, `Android catalog capture failed\n${result}`)

const manifest = JSON.parse(pull('manifest.json').toString())
assert(Array.isArray(manifest.components) && manifest.components.length, 'Empty Android catalog')
const images = new Map()
for (const { id, label, kind, androidSource, status, widthDp, ...paths } of manifest.components) {
  assert(/^[A-Z][A-Za-z0-9]+$/.test(id) && label && androidSource && status === 'native' && widthDp === 360,
    `Invalid Android catalog entry: ${id}`)
  assert(kind === 'primitive' || kind === 'block', `Invalid Android component kind: ${id}`)
  for (const theme of ['light', 'dark']) {
    const name = `${id}-${theme}.png`
    assert(paths[theme] === name && !images.has(name), `Missing or duplicate Android shot: ${name}`)
    const bytes = pull(name)
    verifyPng(bytes, name, widthDp)
    images.set(name, bytes)
  }
}

mkdirSync(output, { recursive: true })
for (const [name, bytes] of images) writeFileSync(new URL(name, output), bytes)
writeFileSync(new URL('manifest.json', output), JSON.stringify(manifest, null, 2) + '\n')
console.log(`Android catalog · ${manifest.components.length} components · ${images.size} verified PNGs`)
