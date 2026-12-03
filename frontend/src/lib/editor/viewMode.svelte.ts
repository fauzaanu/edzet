const directionKey = 'fusedocs.writing-direction'

function savedDirection(): 'ltr' | 'rtl' {
  try {
    if (localStorage.getItem(directionKey) === 'rtl') return 'rtl'
  } catch { /* The preference also works in memory. */ }
  return 'ltr'
}

let direction = $state(savedDirection())

export const writingView = {
  get direction() { return direction },
  set direction(value: 'ltr' | 'rtl') {
    direction = value
    try { localStorage.setItem(directionKey, direction) }
    catch { /* The preference also works in memory. */ }
  },
}
