const tide = document.querySelector('.tide')
const waves = tide.querySelector('svg')
const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)')
const curves = Array.from({ length: 44 }, () => {
  const curve = document.createElementNS(waves.namespaceURI, 'path')
  waves.append(curve)
  return curve
})

// Offset the swell across the ribbon and along each Bézier so crests travel
// through the lines. The central join stays behind the text mask.
function drawTide(seconds) {
  curves.forEach((curve, i) => {
    const phase = seconds * .72 - i * .065
    const ripple = seconds * .47 + i * .048
    const left = 70 + i * 7 + 55 * Math.sin(phase)
    const rise = 570 - i * 8 + 118 * Math.sin(phase - 1.8)
    const fall = 180 + i * 9 + 94 * Math.sin(ripple - 2.6)
    const crest = -180 + i * 14 + 136 * Math.sin(ripple - 4.4)
    const right = 235 - i * 4 + 62 * Math.sin(phase - 5.7)
    curve.setAttribute('d', `M0 ${left} C320 ${rise} 435 ${fall} 745 410 S1170 ${crest} 1440 ${right}`)
  })
}

let inView = false
let frame
let previous
let elapsed = 0
function rollTide(now) {
  if (previous !== undefined) elapsed += Math.min(now - previous, 64)
  previous = now
  drawTide(elapsed / 1000)
  frame = requestAnimationFrame(rollTide)
}

function syncTide() {
  const running = inView && !document.hidden && !reducedMotion.matches
  tide.classList.toggle('rolling', running)
  cancelAnimationFrame(frame)
  previous = undefined
  if (running) frame = requestAnimationFrame(rollTide)
}

drawTide(0)
new IntersectionObserver(([entry]) => {
  inView = entry.isIntersecting
  syncTide()
}).observe(tide)
document.addEventListener('visibilitychange', syncTide)
reducedMotion.addEventListener('change', syncTide)

// Reuse the platform list so the main download always points to a listed installer.
const ua = navigator.userAgent
const platform = /Android|iPhone|iPad|iPod/.test(ua) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  ? null : /Mac/.test(ua) ? 'macos' : /Win/.test(ua) ? 'windows' : /Linux/.test(ua) ? 'linux' : null
const download = document.querySelector('[data-dl]')
if (!platform) {
  download.href = '#download'
  download.removeAttribute('title')
  download.textContent = 'Download Edzet'
} else {
  const group = document.querySelector(`[data-os="${platform}"]`)
  group.classList.add('is-you')
  function chooseInstaller(index) {
    const link = group.querySelectorAll('.dl-row')[index].querySelector('a')
    download.href = link.href
    download.title = link.title
    download.textContent = 'Download for ' + group.querySelector('h3').firstChild.textContent.trim()
  }
  chooseInstaller(0)
  if (platform !== 'macos') {
    navigator.userAgentData?.getHighEntropyValues?.(['architecture']).then(({ architecture }) => {
      if (architecture === 'arm') chooseInstaller(1)
    }).catch(() => {}) // The default installer is also available in the platform list.
  }
}

const benchmarks = document.querySelector('#benchmarks')
function showBenchmarks() {
  if (location.hash === '#benchmarks') benchmarks.open = true
}
// Following the same link again after closing the details does not fire hashchange.
for (const link of document.querySelectorAll('a[href="#benchmarks"]')) {
  link.addEventListener('click', () => { benchmarks.open = true })
}
window.addEventListener('hashchange', showBenchmarks)
showBenchmarks()

const tabList = document.querySelector('.bm-tabs')
const tabs = [...tabList.querySelectorAll('[role="tab"]')]
function selectBenchmark(selected) {
  for (const tab of tabs) {
    const active = tab === selected
    tab.setAttribute('aria-selected', String(active))
    tab.tabIndex = active ? 0 : -1
    document.getElementById(tab.getAttribute('aria-controls')).hidden = !active
  }
}
for (const tab of tabs) {
  tab.addEventListener('click', () => selectBenchmark(tab))
  tab.addEventListener('keydown', event => {
    if (event.altKey || event.ctrlKey || event.metaKey) return
    const index = tabs.indexOf(tab)
    const next = {
      ArrowRight: tabs[(index + 1) % tabs.length],
      ArrowLeft: tabs[(index - 1 + tabs.length) % tabs.length],
      Home: tabs[0],
      End: tabs.at(-1),
    }[event.key]
    if (!next) return
    event.preventDefault()
    selectBenchmark(next)
    next.focus()
  })
}
tabList.hidden = false
selectBenchmark(tabs[0])
