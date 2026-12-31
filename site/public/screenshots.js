// Keep direct links usable without JavaScript and for opening an image in a new tab.
if (typeof HTMLDialogElement !== 'undefined') {
  const viewer = document.createElement('dialog')
  viewer.className = 'viewer'
  viewer.setAttribute('aria-label', 'Screenshot')
  viewer.innerHTML = `
    <button type="button" class="close" autofocus>Close</button>
    <button type="button" class="previous" aria-label="Previous screenshot" aria-keyshortcuts="ArrowLeft">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7"/></svg>
    </button>
    <button type="button" class="next" aria-label="Next screenshot" aria-keyshortcuts="ArrowRight">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5 7 7-7 7"/></svg>
    </button>
    <div class="viewer-caption" role="status" aria-atomic="true"></div>`
  document.body.append(viewer)

  const previous = viewer.querySelector('.previous')
  const next = viewer.querySelector('.next')
  const caption = viewer.querySelector('.viewer-caption')
  const gallery = [...document.querySelectorAll('#workspace a.example')]
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const fine = matchMedia('(pointer: fine)')
  const ease = 'cubic-bezier(0.22, 1, 0.36, 1)'
  let trigger, current, pending, frame
  let index = -1
  let closing = false

  // The untransformed frame stays centered, even if a gesture interrupts a transition.
  function thumbnailPose(rect) {
    if (!rect || !rect.width || !rect.height || rect.bottom <= 0 || rect.top >= innerHeight ||
        rect.right <= 0 || rect.left >= innerWidth) {
      return { transform: 'scale(.94)', opacity: 0 }
    }
    const box = frame.getBoundingClientRect()
    const dx = rect.left - box.left + (rect.width - box.width) / 2
    const dy = rect.top - box.top + (rect.height - box.height) / 2
    return {
      transform: `translate(${dx}px, ${dy}px) scale(${rect.width / box.width}, ${rect.height / box.height})`,
      opacity: 1,
    }
  }

  // A second action can arrive mid-flight. Start at the currently rendered pose.
  function moveOut(node, destination, timing, done) {
    const surface = node.firstElementChild
    const { transform, opacity } = getComputedStyle(surface)
    surface.getAnimations().forEach(animation => animation.cancel())
    surface.animate([{ transform, opacity }, destination], { ...timing, fill: 'forwards' }).onfinish = done
  }

  function featureIndex(link) {
    return gallery.indexOf(link.closest('article')?.querySelector('a.example'))
  }

  async function show(link, direction = 0, origin) {
    const thumbnail = link.querySelector('img')
    const image = new Image()
    image.alt = thumbnail?.alt || link.textContent.trim()
    image.src = link.href
    pending = image
    // Keep the last decoded screenshot visible during rapid navigation.
    try {
      await image.decode()
    } catch {
      if (pending !== image) return
      pending = null
      if (!frame) close()
      else index = featureIndex(current)
      return
    }
    if (pending !== image) return
    pending = null
    const outgoing = frame
    stopTilt()
    current?.classList.remove('viewer-source')
    current = link
    if (thumbnail) current.classList.add('viewer-source')
    frame = document.createElement('div')
    frame.className = 'viewer-image'
    const surface = document.createElement('div')
    surface.className = 'viewer-surface'
    surface.append(image)
    frame.append(surface)
    viewer.prepend(frame)

    if (index >= 0) {
      const title = link.closest('article').querySelector('h4').textContent.trim()
      caption.textContent = `${title} · ${index + 1} / ${gallery.length}`
    }
    if (reduced.matches) {
      outgoing?.remove()
      return
    }
    const rest = { transform: 'none', opacity: 1 }
    if (!outgoing) {
      surface.animate([thumbnailPose(origin), rest], { duration: 360, easing: ease })
      return
    }

    const shift = direction * Math.min(18, innerWidth * .04)
    const timing = { duration: 260, easing: ease }
    outgoing.setAttribute('aria-hidden', 'true')
    moveOut(outgoing, { transform: `translateX(${-shift}px)`, opacity: 0 }, timing, () => outgoing.remove())
    surface.animate([{ transform: `translateX(${shift}px)`, opacity: 0 }, rest], timing)
  }

  function step(direction) {
    if (index < 0 || closing) return
    index = (index + direction + gallery.length) % gallery.length
    show(gallery[index], direction)
  }

  function dismiss() {
    current?.classList.remove('viewer-source')
    viewer.close()
    viewer.querySelectorAll('.viewer-image').forEach(node => node.remove())
    viewer.classList.remove('closing')
    caption.textContent = ''
    trigger.focus({ preventScroll: true })
    frame = current = trigger = null
    closing = false
  }

  function close() {
    if (closing || !viewer.open) return
    closing = true
    pending = null
    stopTilt()
    const thumbnail = current?.querySelector('img')
    if (thumbnail && current !== trigger) {
      const rect = thumbnail.getBoundingClientRect()
      if (rect.top < 0 || rect.bottom > innerHeight) {
        thumbnail.scrollIntoView({ block: 'center', behavior: 'instant' })
      }
    }
    if (!frame || reduced.matches) return dismiss()
    viewer.classList.add('closing')
    moveOut(frame, thumbnailPose(thumbnail?.getBoundingClientRect()), {
      duration: 280, easing: 'cubic-bezier(.4, 0, .2, 1)',
    }, dismiss)
  }

  // Ease towards the pointer, then stop requesting frames once the surface settles.
  let x = 0, y = 0, targetX = 0, targetY = 0, raf = 0
  let lastTime = 0
  function stopTilt() {
    cancelAnimationFrame(raf)
    raf = lastTime = x = y = targetX = targetY = 0
  }
  function resetTilt() {
    stopTilt()
    frame?.firstElementChild.removeAttribute('style')
  }
  function tilt(time) {
    raf = 0
    const amount = lastTime ? 1 - Math.exp(-(time - lastTime) / 120) : .13
    x += (targetX - x) * amount
    y += (targetY - y) * amount
    const moving = Math.abs(x - targetX) + Math.abs(y - targetY) > .001
    if (!moving && !targetX && !targetY) return resetTilt()
    lastTime = moving ? time : 0
    const style = frame.firstElementChild.style
    style.transform = `perspective(2400px) rotateX(${-y * 1.8}deg) rotateY(${x * 1.8}deg)`
    style.setProperty('--glint', `${(x + y * .5) * 24}%`)
    style.setProperty('--shine', Math.min(1, Math.hypot(x, y) * 2))
    if (moving) raf = requestAnimationFrame(tilt)
  }
  function aim(horizontal = 0, vertical = 0) {
    targetX = horizontal
    targetY = vertical
    if (!raf) raf = requestAnimationFrame(tilt)
  }
  viewer.addEventListener('pointermove', event => {
    if (!frame || closing || reduced.matches || !fine.matches || event.pointerType !== 'mouse') return
    const box = frame.getBoundingClientRect()
    const horizontal = (event.clientX - box.left) / box.width * 2 - 1
    const vertical = (event.clientY - box.top) / box.height * 2 - 1
    if (Math.abs(horizontal) <= 1 && Math.abs(vertical) <= 1) aim(horizontal, vertical)
    else if (targetX || targetY) aim()
  })
  viewer.addEventListener('pointerleave', () => {
    if (!closing && (targetX || targetY)) aim()
  })
  fine.addEventListener('change', resetTilt)
  reduced.addEventListener('change', () => {
    resetTilt()
    if (reduced.matches) viewer.getAnimations({ subtree: true }).forEach(animation => animation.finish())
  })

  previous.addEventListener('click', () => step(-1))
  next.addEventListener('click', () => step(1))
  viewer.querySelector('.close').addEventListener('click', close)
  viewer.addEventListener('click', event => {
    if (event.target === viewer) close()
  })
  viewer.addEventListener('cancel', event => {
    event.preventDefault()
    close()
  })
  viewer.addEventListener('keydown', event => {
    if (index < 0 || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
    event.preventDefault()
    step(event.key === 'ArrowRight' ? 1 : -1)
  })

  for (const link of document.querySelectorAll('a.shot, a.detail, a.example')) {
    link.setAttribute('aria-haspopup', 'dialog')
    link.addEventListener('click', event => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || event.button !== 0) return
      event.preventDefault()
      trigger = link
      const origin = link.querySelector('img')?.getBoundingClientRect()
      index = featureIndex(link)
      previous.hidden = next.hidden = caption.hidden = index < 0
      viewer.showModal()
      show(link, 0, origin)
    })
  }
}
