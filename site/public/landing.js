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

// Lazy-load below-the-fold video posters so they never compete with the hero LCP image.
const deferredVideos = [...document.querySelectorAll('video[data-poster]')]
if (deferredVideos.length) {
  const applyPoster = video => {
    const src = video.getAttribute('data-poster')
    if (src) {
      video.poster = src
      video.removeAttribute('data-poster')
    }
  }
  if ('IntersectionObserver' in window) {
    const posterObserver = new IntersectionObserver(entries => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue
        applyPoster(entry.target)
        posterObserver.unobserve(entry.target)
      }
    }, { rootMargin: '300px 0px' })
    for (const video of deferredVideos) posterObserver.observe(video)
  } else {
    for (const video of deferredVideos) applyPoster(video)
  }
}

// Pause hero wave gradients when scrolled offscreen or when the tab is hidden.
const tide = document.querySelector('.tide')
if (tide) {
  let tideVisible = true
  const syncTide = () => tide.classList.toggle('is-paused', document.hidden || !tideVisible)
  if ('IntersectionObserver' in window) {
    new IntersectionObserver(entries => {
      tideVisible = entries[0]?.isIntersecting ?? true
      syncTide()
    }).observe(tide)
  }
  document.addEventListener('visibilitychange', syncTide)
  syncTide()
}
