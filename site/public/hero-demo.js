;(() => {
  const video = document.querySelector('.studio video')
  const button = document.querySelector('.studio-playback')
  if (!video || !button) return

  const motion = matchMedia('(prefers-reduced-motion: reduce)')
  let requested = !motion.matches
  let visible = !('IntersectionObserver' in window)

  function updateButton() {
    button.querySelector('span').textContent = video.paused ? 'Play demo' : 'Pause demo'
    button.querySelector('path').setAttribute('d', video.paused ? 'M3 1 13 7 3 13Z' : 'M2 1h4v12H2zM8 1h4v12H8z')
  }

  function sync() {
    if (!requested || !visible || document.hidden) {
      video.pause()
      return
    }
    // Keep the poster and avoid downloading the movie until playback is wanted.
    if (!video.src) video.src = video.dataset.src
    video.play().catch(updateButton)
  }

  video.addEventListener('play', updateButton)
  video.addEventListener('pause', updateButton)
  button.addEventListener('click', () => {
    requested = video.paused
    sync()
  })
  button.hidden = false
  motion.addEventListener('change', () => {
    requested = !motion.matches
    sync()
  })
  document.addEventListener('visibilitychange', sync)
  if ('IntersectionObserver' in window) {
    new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting
      sync()
    }).observe(video)
  } else {
    sync()
  }
})()
