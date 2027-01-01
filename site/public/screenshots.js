;(() => {
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')

  function setupGallery(gallery) {
    const project = gallery.closest('article')
    const video = gallery.querySelector('video')
    let nearby = false
    let pausedByUser = false
    const panels = Array.from(gallery.children)
    const list = document.createElement('div')
    list.className = 'media-tabs'
    list.setAttribute('role', 'tablist')
    list.setAttribute('aria-label', project.querySelector('h3').textContent + ' recording and files')
    gallery.id = project.id + '-media'
    gallery.setAttribute('role', 'tabpanel')
    gallery.before(list)

    const tabs = panels.map((panel, index) => {
      const tab = document.createElement('button')
      tab.type = 'button'
      tab.id = gallery.id + '-' + index
      tab.setAttribute('role', 'tab')
      tab.setAttribute('aria-controls', gallery.id)
      tab.textContent = panel.dataset.label
      const image = panel.querySelector('img')
      if (image) {
        const thumbnail = image.cloneNode()
        thumbnail.alt = ''
        tab.prepend(thumbnail)
      }
      tab.addEventListener('click', () => select(index))
      list.append(tab)
      return tab
    })

    function select(index) {
      tabs.forEach((tab, i) => {
        tab.setAttribute('aria-selected', i === index)
        tab.tabIndex = i === index ? 0 : -1
        panels[i].hidden = i !== index
      })
      gallery.setAttribute('aria-labelledby', tabs[index].id)
      gallery.tabIndex = video.hidden ? 0 : -1
      syncPlayback()
    }

    list.addEventListener('keydown', event => {
      const index = tabs.indexOf(event.target)
      const next = {
        ArrowLeft: (index + tabs.length - 1) % tabs.length,
        ArrowRight: (index + 1) % tabs.length,
        Home: 0,
        End: tabs.length - 1
      }[event.key]
      if (next === undefined) return
      event.preventDefault()
      tabs[next].focus()
      select(next)
    })

    // Preserve manual pauses across both scrolling and switching files.
    video.addEventListener('pause', () => {
      if (video.paused && !video.hidden && nearby && !reduced.matches) pausedByUser = true
    })
    video.addEventListener('play', () => { pausedByUser = false })

    function syncPlayback() {
      if (!nearby || video.hidden || reduced.matches) {
        video.pause()
      } else if (!pausedByUser) {
        // Native controls remain available if the browser blocks autoplay.
        video.play().catch(() => {})
      }
    }

    if ('IntersectionObserver' in window) {
      const observer = new IntersectionObserver(([entry]) => {
        nearby = entry.intersectionRatio >= .05
        syncPlayback()
      }, { rootMargin: '300px 0px', threshold: .05 })
      observer.observe(gallery)
    } else {
      nearby = true
    }
    reduced.addEventListener('change', syncPlayback)
    video.src = gallery.dataset.video
    select(0)
  }

  document.querySelectorAll('#use-cases .media-gallery').forEach(setupGallery)
})()
