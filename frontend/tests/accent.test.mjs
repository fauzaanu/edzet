import assert from 'node:assert/strict'
import { test } from 'node:test'
import { accentPalette, accentPresets, defaultAccent } from '../src/lib/accent.ts'

const channels = hex => hex.slice(1).match(/../g).map(s => parseInt(s, 16))
function brightness(rgb) {
  return rgb.reduce((sum, channel, i) => {
    const c = channel / 255
    return sum + [0.2126, 0.7152, 0.0722][i] * (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
  }, 0)
}

function check(foreground, background, tint) {
  const fg = brightness(channels(foreground))
  const bg = brightness(channels(background).map((c, i) => tint ? Math.round(c * 0.87 + channels(tint)[i] * 0.13) : c))
  assert.ok((Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05) >= 4.5, foreground + ' on ' + background)
}

test('accent text on selected surfaces and solid button labels keep 4.5:1 contrast', () => {
  for (const color of [...accentPresets.map(([, hex]) => hex), '#000000', '#FFFFFF', '#ffff00', '#0000ff', '#999999', '#ff00ff']) {
    const { light, dark, fill, ink } = accentPalette(color)
    check(ink, color)
    check(light, '#e6e9ee', fill)
    check(dark, '#30343c', dark)
    check('#ffffff', fill)
    check('#04120b', dark)
  }
})

test('Edzet uses brand emerald by default and keeps Blue available as a preference', () => {
  assert.deepEqual(accentPresets[0], ['Emerald', '#087450'])
  assert.equal(defaultAccent, accentPresets[0][1])
  const { light, dark, fill } = accentPalette(defaultAccent)
  assert.equal(fill, '#087450')
  assert.equal(light, '#065a3e')
  for (const surface of ['#ffffff', '#f7f8fa', '#eef0f4']) check(light, surface)
  for (const surface of ['#1f2227', '#191b1f']) check(dark, surface)
  assert.equal(accentPresets.find(([name]) => name === 'Blue')[1], '#1a73e8')
})

test('invalid colors fall back to emerald and case does not affect the palette', () => {
  for (const seed of ['red', '#fff', '#12345678', '#abcdef;', defaultAccent.toUpperCase()]) {
    assert.deepEqual(accentPalette(seed), accentPalette(defaultAccent))
  }
})

test('Chemical Light clears 9:1 on dark paper, chrome, and filled controls', () => {
  const { dark } = accentPalette(defaultAccent)
  assert.equal(dark, '#3ee882')
  const luminance = brightness(channels(dark))
  assert.ok(luminance >= 0.55)
  for (const surface of ['#1f2227', '#191b1f', '#04120b', '#141518']) {
    assert.ok((luminance + 0.05) / (brightness(channels(surface)) + 0.05) > 9, surface)
  }
})
