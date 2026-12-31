// Probe in a worker so expected 404s during recording don't pollute the page console.
if (typeof document === 'undefined') {
  self.onmessage = async ({ data: url }) => {
    let available = false
    try {
      const response = await fetch(url, { method: 'HEAD', cache: 'no-store' })
      available = response.ok && response.headers.get('content-type')?.startsWith('video/')
    } catch {
      // The screenshot remains usable offline.
    }
    self.postMessage({ url, available })
  }
} else if ('IntersectionObserver' in window && 'Worker' in window) {
  const script = document.currentScript.src
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const local = location.hostname === '127.0.0.1' || location.hostname === 'localhost'
  const stages = document.querySelectorAll('#workspace [data-video]')
  const nearby = new Set()
  const pending = new Map()
  let worker

  function probe(stage) {
    const url = stage.dataset.video
    if (pending.has(url)) return
    if (!worker) {
      worker = new Worker(script)
      worker.onmessage = ({ data: { url, available } }) => {
        const stage = pending.get(url)
        pending.delete(url)
        if (!nearby.has(stage)) return
        if (available) mount(stage)
        else retry(stage)
      }
    }
    pending.set(url, stage)
    worker.postMessage(url)
  }

  function retry(stage) {
    if (!local || !nearby.has(stage)) return
    pending.set(stage.dataset.video, stage)
    setTimeout(() => {
      pending.delete(stage.dataset.video)
      if (nearby.has(stage)) probe(stage)
    }, 4000)
  }

  function play(video) {
    video.play().catch(error => {
      // A browser may require a user gesture even for muted autoplay.
      if (error.name === 'NotAllowedError') {
        video.parentElement.classList.add('paused')
      }
    })
  }

  function mount(stage) {
    const button = document.createElement('button')
    const video = document.createElement('video')
    button.type = 'button'
    const title = stage.closest('article').querySelector('h3').textContent
    button.setAttribute('aria-label', 'Play ' + title)
    video.autoplay = video.loop = video.playsInline = true
    video.defaultMuted = video.muted = true
    video.poster = stage.querySelector('img').src
    video.addEventListener('play', () => {
      if (!nearby.has(stage)) return video.pause()
      button.classList.remove('paused')
      button.setAttribute('aria-label', 'Pause ' + title)
    })
    video.addEventListener('pause', () => button.setAttribute('aria-label', 'Play ' + title))
    video.addEventListener('error', () => {
      if (!button.isConnected) return
      button.remove()
      retry(stage)
    })
    button.addEventListener('click', () => {
      if (video.paused) play(video)
      else {
        button.classList.add('paused')
        video.pause()
      }
    })
    button.append(video)
    stage.append(button)
    video.src = stage.dataset.video
    play(video)
  }

  const observer = new IntersectionObserver(entries => {
    for (const { target: stage, intersectionRatio } of entries) {
      const video = stage.querySelector('video')
      if (intersectionRatio >= .05 && !reduced.matches) {
        nearby.add(stage)
        if (!video) probe(stage)
        else if (!video.parentElement.classList.contains('paused')) play(video)
      } else {
        nearby.delete(stage)
        video?.pause()
      }
    }
  }, { rootMargin: '300px 0px', threshold: .05 })

  function syncMotion() {
    if (!reduced.matches) {
      stages.forEach(stage => observer.observe(stage))
      return
    }
    observer.disconnect()
    nearby.clear()
    for (const stage of stages) {
      const video = stage.querySelector('video')
      if (!video) continue
      video.pause()
      video.parentElement.remove()
      video.removeAttribute('src')
      video.load()
    }
  }

  reduced.addEventListener('change', syncMotion)
  syncMotion()
}
