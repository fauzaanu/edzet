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
    check('#141518', dark)
  }
})

test('invalid colors fall back to blue and case does not affect the palette', () => {
  for (const seed of ['red', '#fff', '#12345678', '#abcdef;', defaultAccent.toUpperCase()]) {
    assert.deepEqual(accentPalette(seed), accentPalette(defaultAccent))
  }
})
