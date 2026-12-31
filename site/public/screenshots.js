// Keep direct links usable without JavaScript and for opening an image in a new tab.
if (typeof HTMLDialogElement !== 'undefined') {
  const viewer = document.createElement('dialog')
  viewer.className = 'viewer'
  viewer.setAttribute('aria-label', 'Screenshot')
  viewer.innerHTML = `
    <div class="viewer-bar">
      <button type="button" class="zoom">Zoom in</button>
      <button type="button" class="close" autofocus>Close</button>
    </div>
    <div class="viewer-image" tabindex="0"></div>`
  document.body.append(viewer)

  const viewport = viewer.querySelector('.viewer-image')
  const image = new Image()
  const zoom = viewer.querySelector('.zoom')
  function setZoom(expanded) {
    viewer.classList.toggle('expanded', expanded)
    zoom.textContent = expanded ? 'Fit to screen' : 'Zoom in'
    if (expanded) {
      viewport.scrollLeft = (viewport.scrollWidth - viewport.clientWidth) / 2
      viewport.scrollTop = (viewport.scrollHeight - viewport.clientHeight) / 2
    }
  }
  zoom.addEventListener('click', () => setZoom(!viewer.classList.contains('expanded')))
  image.addEventListener('click', () => setZoom(!viewer.classList.contains('expanded')))
  viewer.querySelector('.close').addEventListener('click', () => viewer.close())
  viewer.addEventListener('click', event => {
    if (event.target === viewer || event.target === viewport) viewer.close()
  })
  for (const link of document.querySelectorAll('a.shot, a.detail, a.example')) {
    link.setAttribute('aria-haspopup', 'dialog')
    link.addEventListener('click', event => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || event.button !== 0) return
      event.preventDefault()
      const thumbnail = link.querySelector('img')
      image.alt = thumbnail?.alt || link.textContent.trim()
      if (thumbnail) image.width = Number(thumbnail.getAttribute('width'))
      else image.removeAttribute('width')
      image.src = link.href
      viewport.append(image)
      setZoom(false)
      viewer.showModal()
    })
  }
}
