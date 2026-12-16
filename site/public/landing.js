const waves = document.querySelector('.tide svg')
for (let i = 0; i < 44; i++) {
  const curve = document.createElementNS(waves.namespaceURI, 'path')
  curve.setAttribute('d', `M0 ${70+i*7} C320 ${570-i*8} 435 ${180+i*9} 745 410 S1170 ${-180+i*14} 1440 ${235-i*4}`)
  waves.append(curve)
}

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
