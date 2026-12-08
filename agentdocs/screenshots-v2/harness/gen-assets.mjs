// Writes six simple placeholder illustrations (SVG, no AI generation) for the
// sample presentation into assets/. Portrait 520×640 scenes in sepia and teal.
import { writeFileSync, mkdirSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const out = join(dirname(fileURLToPath(import.meta.url)), 'assets')
mkdirSync(out, { recursive: true })

const W = 520, H = 640
const palettes = [
  ['#f6d9a8', '#f3b67a', '#2f8f95', '#13545c', '#f8e7c4'],
  ['#efe1c6', '#d9b98c', '#7b9a8f', '#425f5a', '#f3e8d2'],
  ['#fbe3b8', '#f0a868', '#1f7f8c', '#0b4a57', '#fff1d6'],
  ['#e7eedf', '#c7dccf', '#4fa3a5', '#1b6a72', '#f2f6ea'],
  ['#f9dcc0', '#e89a6c', '#3c8c96', '#164f5a', '#fde9d3'],
  ['#f4e4c9', '#e2bd85', '#2a7f86', '#11505a', '#faefdc'],
]
const palm = (x, y, s, c) => `
  <path d="M${x} ${y} q ${6 * s} ${-60 * s} ${-4 * s} ${-120 * s}" stroke="${c}" stroke-width="${5 * s}" fill="none" stroke-linecap="round"/>
  ${[[-60, -10], [-40, 25], [10, -40], [50, -5], [45, 30], [-15, 40]].map(([dx, dy]) =>
    `<path d="M${x - 4 * s} ${y - 120 * s} q ${dx * s * 0.5} ${(dy - 30) * s * 0.5} ${dx * s} ${dy * s}" stroke="${c}" stroke-width="${4 * s}" fill="none" stroke-linecap="round"/>`).join('')}`
const dhoni = (x, y, s, hull, sail) => `
  <g transform="translate(${x} ${y}) scale(${s})">
    <path d="M-90 0 Q -70 26 0 28 Q 70 26 100 -18 L 84 -6 Q 0 4 -90 0 Z" fill="${hull}"/>
    <path d="M100 -18 q 10 -10 6 -26" stroke="${hull}" stroke-width="5" fill="none" stroke-linecap="round"/>
    <path d="M-10 -2 L -10 -120" stroke="${hull}" stroke-width="4"/>
    <path d="M-8 -116 Q 40 -70 -6 -10 Z" fill="${sail}" opacity=".92"/>
  </g>`
const waves = (y, c, n = 5) => Array.from({ length: n }, (_, i) =>
  `<path d="M0 ${y + i * 26} q 40 -10 80 0 t 80 0 t 80 0 t 80 0 t 80 0 t 80 0 t 80 0" stroke="${c}" stroke-width="2" fill="none" opacity="${0.35 - i * 0.05}"/>`).join('')

function scene(i) {
  const [sky1, sky2, sea1, sea2, light] = palettes[i]
  const horizon = [380, 360, 330, 400, 350, 370][i]
  const sunY = [250, 180, 200, 150, 280, 220][i]
  const extra = [
    // 0: island and dhoni at sunrise
    `<ellipse cx="300" cy="${horizon + 6}" rx="150" ry="22" fill="#e9d3a4"/><ellipse cx="300" cy="${horizon}" rx="120" ry="16" fill="#5e7d52"/>
     ${palm(270, horizon - 4, 1, '#3d4f37')}${palm(330, horizon - 2, 0.8, '#3d4f37')}${dhoni(150, horizon + 90, 0.9, '#5a3b22', light)}`,
    // 1: boatyard: hull on trestles with planks
    `<rect x="0" y="${horizon}" width="${W}" height="${H - horizon}" fill="#e7d3ad"/>
     <path d="M70 ${horizon + 120} Q 260 ${horizon + 200} 450 ${horizon + 90} L 430 ${horizon + 70} Q 260 ${horizon + 150} 90 ${horizon + 100} Z" fill="#7a4e2c"/>
     ${[0, 1, 2, 3].map(k => `<path d="M${95 + k * 8} ${horizon + 104 - k * 10} Q 260 ${horizon + 168 - k * 12} ${425 - k * 6} ${horizon + 74 - k * 10}" stroke="#a87445" stroke-width="5" fill="none"/>`).join('')}
     <rect x="120" y="${horizon + 140}" width="14" height="60" fill="#5a3b22"/><rect x="380" y="${horizon + 110}" width="14" height="70" fill="#5a3b22"/>
     ${palm(470, horizon + 10, 1.1, '#45573c')}${palm(40, horizon + 20, 0.9, '#45573c')}`,
    // 2: pole-and-line fishing with spray
    `${dhoni(260, horizon + 140, 1.5, '#4b2f1b', light)}
     ${[[200, -150], [300, -170], [360, -130]].map(([x, dy]) => `<path d="M${x} ${horizon + 120} q 60 ${dy} 160 ${dy - 30}" stroke="#2b2b2b" stroke-width="2.5" fill="none"/>`).join('')}
     ${Array.from({ length: 24 }, (_, k) => `<circle cx="${80 + (k * 53) % 380}" cy="${horizon + 150 + (k * 17) % 50}" r="${2 + (k % 4)}" fill="#fff" opacity=".8"/>`).join('')}`,
    // 3: calm lagoon, net and baitfish
    `<ellipse cx="260" cy="${horizon + 140}" rx="190" ry="40" fill="#8fd0c9" opacity=".6"/>
     ${dhoni(300, horizon + 70, 1.1, '#5a3b22', light)}
     <path d="M140 ${horizon + 120} q 40 50 90 0" stroke="#3a3a3a" stroke-width="2" fill="#ffffff55"/>
     ${Array.from({ length: 14 }, (_, k) => `<path d="M${120 + k * 22} ${horizon + 160 + (k % 3) * 12} l 12 -4 l 0 8 z" fill="#d9e4e6"/>`).join('')}`,
    // 4: night/evening sky with lamps over a harbour
    `${Array.from({ length: 30 }, (_, k) => `<circle cx="${(k * 97) % W}" cy="${(k * 43) % (horizon - 40)}" r="1.4" fill="#fff" opacity=".7"/>`).join('')}
     <rect x="0" y="${horizon - 10}" width="${W}" height="14" fill="#6b5a48"/>
     ${dhoni(140, horizon + 70, 0.8, '#3d2a1a', light)}${dhoni(380, horizon + 110, 0.9, '#3d2a1a', light)}`,
    // 5: tuna catch on the deck at golden hour
    `${dhoni(260, horizon + 150, 1.7, '#5a3b22', light)}
     ${[0, 1, 2].map(k => `<ellipse cx="${200 + k * 60}" cy="${horizon + 110 - k * 6}" rx="34" ry="11" fill="#2f4858"/><path d="M${232 + k * 60} ${horizon + 110 - k * 6} l 16 -10 l 0 20 z" fill="#2f4858"/>`).join('')}`,
  ][i]
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}">
  <defs>
    <linearGradient id="sky" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${i === 4 ? '#2a3d5c' : sky1}"/><stop offset="1" stop-color="${i === 4 ? '#e89a6c' : sky2}"/></linearGradient>
    <linearGradient id="sea" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${sea1}"/><stop offset="1" stop-color="${sea2}"/></linearGradient>
    <radialGradient id="sun"><stop offset="0" stop-color="#fff6dc"/><stop offset="1" stop-color="#fff6dc" stop-opacity="0"/></radialGradient>
    <filter id="paper"><feTurbulence baseFrequency=".9" numOctaves="2" seed="${i + 3}"/><feColorMatrix values="0 0 0 0 .45  0 0 0 0 .35  0 0 0 0 .2  0 0 0 .08 0"/><feComposite in2="SourceGraphic" operator="in"/></filter>
  </defs>
  <rect width="${W}" height="${H}" fill="url(#sky)"/>
  <circle cx="${[360, 140, 400, 120, 260, 380][i]}" cy="${sunY}" r="120" fill="url(#sun)"/>
  <circle cx="${[360, 140, 400, 120, 260, 380][i]}" cy="${sunY}" r="38" fill="#fff3cf" opacity=".95"/>
  <rect y="${horizon}" width="${W}" height="${H - horizon}" fill="url(#sea)"/>
  ${waves(horizon + 30, light)}
  ${extra}
  <rect width="${W}" height="${H}" filter="url(#paper)"/>
</svg>`
}

for (let i = 0; i < 6; i++) writeFileSync(join(out, `slide-${i + 1}.svg`), scene(i))
console.log('wrote 6 illustrations to', out)
