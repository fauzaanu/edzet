// Link to a listed installer or the Linux build instructions.
const ua = navigator.userAgent
const platform = /Android|iPhone|iPad|iPod/.test(ua) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  ? null : /Mac/.test(ua) ? 'macos' : /Win/.test(ua) ? 'windows' : /Linux/.test(ua) ? 'linux' : null
const download = document.querySelector('[data-dl]')
if (!platform) {
  download.href = '#download'
  download.removeAttribute('title')
  download.textContent = 'Download Edzet'
} else if (platform === 'linux') {
  document.querySelector('[data-os="linux"]').classList.add('is-you')
  for (const link of [download, document.querySelector('.nav-cta')]) {
    link.href = '#download'
    link.textContent = 'Build for Linux'
  }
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

const copyLinux = document.querySelector('[data-copy-linux]')
if (copyLinux) {
  const command = document.getElementById('linux-command')
  const label = copyLinux.querySelector('span')
  let reset
  copyLinux.hidden = false
  copyLinux.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(command.textContent)
      label.textContent = 'Copied'
    } catch {
      window.getSelection().selectAllChildren(command)
      label.textContent = 'Selected'
    }
    clearTimeout(reset)
    reset = setTimeout(() => { label.textContent = 'Copy' }, 1800)
  })
}

// Measure the stationary wrapper so the tilt never feeds back into scroll progress.
const demo = document.querySelector('.demo-wrap')
if (demo) {
  const project = demo.querySelector('.project')
  const motion = matchMedia('(prefers-reduced-motion: no-preference)')
  let distance, progress, target, frame, previous

  function scrollProgress() {
    return Math.min(1, Math.max(0, window.scrollY / distance))
  }

  function paintTilt() {
    const eased = progress * progress * (3 - 2 * progress)
    project.style.setProperty('--tilt-progress', eased)
  }

  function glide(now) {
    const dt = Math.max(0, now - previous)
    previous = now
    progress += (target - progress) * (1 - Math.exp(-dt / 72))
    if (Math.abs(target - progress) < .001) progress = target
    paintTilt()
    frame = progress === target ? null : requestAnimationFrame(glide)
  }

  function trackScroll() {
    target = scrollProgress()
    if (frame == null && progress !== target) {
      previous = performance.now()
      frame = requestAnimationFrame(glide)
    }
  }

  function measureTilt() {
    const rect = demo.getBoundingClientRect()
    distance = Math.max(120, window.scrollY + rect.top + (rect.height - window.innerHeight) / 2)
  }

  function resizeTilt() {
    if (!motion.matches) return
    measureTilt()
    trackScroll()
  }

  function syncTilt() {
    cancelAnimationFrame(frame)
    frame = null
    window.removeEventListener('scroll', trackScroll)
    if (!motion.matches) {
      project.style.removeProperty('--tilt-progress')
      return
    }
    measureTilt()
    progress = scrollProgress()
    paintTilt()
    window.addEventListener('scroll', trackScroll, { passive: true })
  }

  motion.addEventListener('change', syncTilt)
  window.addEventListener('resize', resizeTilt)
  window.addEventListener('pageshow', syncTilt)
  document.fonts.ready.then(resizeTilt)
  syncTilt()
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
  let position = visits.indexOf(pair.querySelector('[data-node][aria-current]').dataset.node)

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
    const url = pair.querySelector(`[data-node="${id}"]`).dataset.url
    address.textContent = url.replace(/^https:\/\/www\./, '')
    pair.querySelector('[aria-current]').removeAttribute('aria-current')
    pair.querySelector(`[data-node="${id}"]`).setAttribute('aria-current', 'page')
    pair.querySelector('[data-page]:not([hidden])').hidden = true
    pair.querySelector(`[data-page="${id}"]`).hidden = false
    pair.dispatchEvent(new Event('trailchange'))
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
    if (pages.hidden || !pages.offsetWidth) return
    const surface = pages.parentElement
    pages.style.left = Math.max(8, Math.min(pages.offsetLeft, surface.clientWidth - pages.offsetWidth - 8)) + 'px'
    pages.style.top = Math.max(8, Math.min(pages.offsetTop, surface.clientHeight - pages.offsetHeight - 8)) + 'px'
  }
  const bounds = new ResizeObserver(constrainPages)
  bounds.observe(pages)
  bounds.observe(pages.parentElement)
}

// Keep every screenshot and its direct link available without JavaScript.
const filters = document.querySelector('#workspace .workspace-nav')
if (filters) {
  const gallery = document.querySelector('#workspace .gallery')
  const tiles = gallery.querySelectorAll('article')
  const buttons = filters.querySelectorAll('button')
  function filterWorkspace(category) {
    for (const button of buttons) button.setAttribute('aria-pressed', button.value === category)
    for (const tile of tiles) tile.hidden = category !== 'all' && tile.dataset.category !== category
    if (category === 'all') delete gallery.dataset.filter
    else gallery.dataset.filter = category
    if (matchMedia('(prefers-reduced-motion: no-preference)').matches) {
      gallery.animate({ opacity: [.65, 1] }, { duration: 200, easing: 'ease-out' })
    }
  }
  for (const button of buttons) {
    button.addEventListener('click', () => filterWorkspace(button.value))
  }
  filters.hidden = false
  window.addEventListener('hashchange', () => {
    const tile = document.getElementById(location.hash.slice(1))?.closest('#workspace article')
    if (tile?.hidden) {
      filterWorkspace('all')
      tile.scrollIntoView()
    }
  })
}
