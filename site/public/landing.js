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

// Keep the preview and its plain-text trail in sync without navigating away.
const pair = document.querySelector('.file-pair')
if (pair) {
  const back = pair.querySelector('[data-back]')
  const forward = pair.querySelector('[data-forward]')
  const nodes = pair.querySelectorAll('[data-node]')
  const active = pair.querySelector('[data-active-node]')
  const marker = pair.querySelector('.tok-active')
  const address = pair.querySelector('.trail-address span')
  const visits = Array.from(nodes, node => node.dataset.node)
  const pages = pair.querySelector('.trail-pages')
  const toggle = pair.querySelector('[data-pages]')
  const grip = pair.querySelector('[data-grip]')
  const search = pair.querySelector('[data-search]')
  const filter = pair.querySelector('#trail-filter')
  const tools = pair.querySelector('[data-tools]')
  const menu = pair.querySelector('#trail-tools')
  const pin = pair.querySelector('[data-pin]')
  const note = pair.querySelector('#trail-note')
  let position = visits.indexOf(active.textContent)

  function filterPages() {
    const term = filter.value.trim().toLowerCase()
    for (const node of nodes) {
      const page = pair.querySelector(`[data-page="${node.dataset.node}"] h3`)
      node.hidden = !page.textContent.toLowerCase().includes(term)
    }
    pages.querySelector('[role=status]').hidden = !!pages.querySelector('[data-node]:not([hidden])')
  }

  function openPanel(trigger) {
    filter.hidden = trigger !== search
    menu.hidden = trigger !== tools
    pages.querySelector('.trail-tabs').hidden = !menu.hidden
    search.setAttribute('aria-expanded', String(!filter.hidden))
    tools.setAttribute('aria-expanded', String(!menu.hidden))
    filter.value = ''
    filterPages()
    if (!filter.hidden) filter.focus()
  }

  function showNote(visible) {
    note.hidden = !visible
    pin.setAttribute('aria-expanded', String(visible))
  }

  function showVisit(index) {
    openPanel()
    position = index
    const id = visits[index]
    const line = pair.querySelector(`[data-line="${id}"]`)
    const url = line.querySelector('.tok-url').textContent.slice(1, -1)
    address.textContent = url.replace(/^https:\/\/www\./, '')
    pair.querySelector('[aria-current]').removeAttribute('aria-current')
    pair.querySelector(`[data-node="${id}"]`).setAttribute('aria-current', 'page')
    pair.querySelector('[data-page]:not([hidden])').hidden = true
    pair.querySelector(`[data-page="${id}"]`).hidden = false
    active.textContent = id
    line.append(marker)
    back.disabled = index === 0
    forward.disabled = index === visits.length - 1
    showNote(true)
  }

  for (const button of pair.querySelectorAll('.file-pane-ui button')) button.disabled = false
  showVisit(position)
  for (const node of nodes) {
    node.addEventListener('click', () => {
      if (node.dataset.node === visits[position]) return showVisit(position)
      visits.splice(position + 1, Infinity, node.dataset.node)
      showVisit(position + 1)
    })
  }
  back.addEventListener('click', () => showVisit(position - 1))
  forward.addEventListener('click', () => showVisit(position + 1))
  pair.querySelector('[data-reload]').addEventListener('click', () => showVisit(position))
  pin.addEventListener('click', () => showNote(note.hidden))
  pair.querySelector('[data-close]').addEventListener('click', () => {
    showNote(false)
    pin.focus()
  })
  pair.querySelector('[data-notes]').addEventListener('click', () => {
    pair.querySelector('[data-node="n3"]').click()
    pin.focus()
  })
  toggle.addEventListener('click', () => {
    openPanel()
    pages.hidden = !pages.hidden
    toggle.setAttribute('aria-expanded', String(!pages.hidden))
  })
  search.addEventListener('click', () => openPanel(filter.hidden ? search : null))
  tools.addEventListener('click', () => openPanel(menu.hidden ? tools : null))
  filter.addEventListener('input', filterPages)
  pages.addEventListener('keydown', event => {
    if (event.key === 'Escape') {
      const trigger = menu.hidden ? search : tools
      openPanel()
      trigger.focus()
    } else if (event.key === 'Enter' && event.target === filter) {
      const match = pages.querySelector('[data-node]:not([hidden])')
      match?.click()
      match?.focus()
    }
  })

  // Keep the floating controls inside the sample, even after it resizes.
  let drag
  grip.addEventListener('pointerdown', event => {
    if (event.button !== 0) return
    grip.setPointerCapture(event.pointerId)
    drag = { x: event.clientX, y: event.clientY, left: pages.offsetLeft, top: pages.offsetTop }
  })
  grip.addEventListener('pointermove', event => {
    if (!drag || !grip.hasPointerCapture(event.pointerId)) return
    const dx = event.clientX - drag.x
    const dy = event.clientY - drag.y
    if (Math.hypot(dx, dy) < 4) return
    drag.moved = true
    pages.style.left = (drag.left + dx) + 'px'
    pages.style.top = (drag.top + dy) + 'px'
    constrainPages()
  })
  grip.addEventListener('click', event => {
    if (!event.detail || !drag?.moved) {
      toggle.click()
      toggle.focus()
    }
  })
  function constrainPages() {
    if (pages.hidden) return
    const surface = pages.parentElement
    pages.style.left = Math.max(8, Math.min(pages.offsetLeft, surface.clientWidth - pages.offsetWidth - 8)) + 'px'
    pages.style.top = Math.max(8, Math.min(pages.offsetTop, surface.clientHeight - pages.offsetHeight - 8)) + 'px'
  }
  const bounds = new ResizeObserver(constrainPages)
  bounds.observe(pages)
  bounds.observe(pages.parentElement)
}
