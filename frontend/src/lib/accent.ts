export const defaultAccent = '#087450'
export const accentPresets = [
  ['Emerald', defaultAccent], ['Teal', '#00878c'], ['Violet', '#8052d6'],
  ['Rose', '#cd3567'], ['Orange', '#d86b17'], ['Blue', '#1a73e8'],
]

function luminance(rgb: number[]) {
  const [r, g, b] = rgb.map(channel => {
    const s = channel / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

// Keep the chosen hue, mixing toward black or white only as far as needed.
// Test rounded sRGB channels so the rendered color meets the same limit.
function tone(rgb: number[], limit: number, towards: 0 | 255) {
  const meets = (color: number[]) => towards ? luminance(color) >= limit : luminance(color) <= limit
  let color = rgb
  if (!meets(rgb)) {
    let low = 0, high = 256
    const mix = (step: number) => rgb.map(c => Math.round(c + (towards - c) * step / 256))
    while (high - low > 1) {
      const mid = Math.floor((low + high) / 2)
      if (meets(mix(mid))) high = mid
      else low = mid
    }
    color = mix(high)
  }
  return '#' + color.map(channel => channel.toString(16).padStart(2, '0')).join('')
}

export function accentPalette(hex: string) {
  const seed = /^#[0-9a-f]{6}$/i.test(hex) ? hex : defaultAccent
  const brand = seed.toLowerCase() === defaultAccent
  const rgb = [1, 3, 5].map(i => parseInt(seed.slice(i, i + 2), 16))
  // Leave room for selected backgrounds on both themes. Solid light-mode
  // buttons have white labels, while dark-mode buttons use dark ink.
  return {
    ink: luminance(rgb) > 0.18 ? '#000000' : '#ffffff',
    // Edzet's brand pairs the primary fill with a stronger foreground.
    light: brand ? '#065a3e' : tone(rgb, 0.098, 0),
    dark: brand ? '#3ee882' : tone(rgb, 0.55, 255),
    fill: tone(rgb, 0.18, 0),
  }
}
