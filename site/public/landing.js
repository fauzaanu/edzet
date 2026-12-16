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

const dialog = document.querySelector('dialog')
const video = dialog.querySelector('video')
for (const link of document.querySelectorAll('.watch')) {
  link.addEventListener('click', event => {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || !dialog.showModal) return
    event.preventDefault()
    dialog.querySelector('h2').textContent = link.querySelector('img').alt
    video.src = link.href
    video.poster = link.querySelector('img').src
    dialog.showModal()
    video.play().catch(() => {}) // Native video controls remain available.
  })
}
dialog.addEventListener('click', event => {
  if (event.target === dialog) dialog.close()
})
dialog.addEventListener('close', () => {
  video.pause()
  video.removeAttribute('src')
  video.load()
})

for (const button of document.querySelectorAll('.copy')) {
  if (!navigator.clipboard?.writeText) continue
  const label = button.querySelector('span')
  const prompt = button.previousElementSibling
  let reset
  button.hidden = false
  button.addEventListener('click', async () => {
    clearTimeout(reset)
    try {
      await navigator.clipboard.writeText(prompt.textContent)
      label.textContent = 'Copied'
    } catch {
      const selection = window.getSelection()
      selection.selectAllChildren(prompt)
      label.textContent = 'Select Copy to finish'
    }
    reset = setTimeout(() => { label.textContent = 'Copy prompt' }, 2000)
  })
}

function showBenchmarks() {
  if (location.hash === '#benchmarks') document.querySelector('#benchmarks').open = true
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
