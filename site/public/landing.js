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

// Without scripting, each filename jumps to the corresponding workspace tool.
const project = document.querySelector('.project')
const preview = project.querySelector('.shot')
const brief = preview.querySelector('img').cloneNode()
const excerpt = project.querySelector('pre')
const samples = {
  'hero-studio': excerpt.textContent,
  sheets: '## Forecast\n\nA1\tRevenue\nB1\t1200000',
  slides: '# Q4 Stakeholder Review\n\n---\n\n## Revenue & costs',
  design: '---\nedzet: 1\nkind: design\ntitle: Annual Summit\n---',
  canvas: '---\nedzet: 1\nkind: canvas\ntitle: Q4 Launch\n---',
  browser: '---\nedzet: 1\nkind: browser\ntitle: Market research\n---'
}
for (const file of project.querySelectorAll('[data-preview]')) {
  file.addEventListener('click', event => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || event.button !== 0) return
    event.preventDefault()
    if (file.hasAttribute('aria-current')) return
    project.querySelector('[aria-current]').removeAttribute('aria-current')
    file.setAttribute('aria-current', 'true')
    const key = file.dataset.preview
    excerpt.textContent = samples[key]
    const image = key === 'hero-studio' ? brief : document.querySelector(file.hash + ' img')
    const next = image.cloneNode()
    next.loading = 'eager'
    preview.href = next.src
    preview.replaceChildren(next)
  })
}

// Show the footer as a persistent bottom bar once the user scrolls past the hero section.
const hero = document.querySelector('.opening')
const footer = document.querySelector('footer')
if (hero && footer && 'IntersectionObserver' in window) {
  document.body.classList.add('docked-footer')
  const setFooterVisible = visible => {
    footer.classList.toggle('is-visible', visible)
    footer.toggleAttribute('inert', !visible)
  }
  const syncFooter = () => {
    const pastHero = hero.getBoundingClientRect().bottom <= 16
    setFooterVisible(pastHero)
  }
  const observer = new IntersectionObserver(entries => {
    const entry = entries[0]
    setFooterVisible(!entry.isIntersecting && entry.boundingClientRect.bottom <= 16)
  }, { threshold: 0, rootMargin: '-16px 0px 0px 0px' })
  observer.observe(hero)
  syncFooter()
}
