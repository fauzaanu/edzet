// The one relative timestamp every Home screen shows under a recent card.
// UI chrome is English-only, so dates use English formats.
const shortDate = new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric' })
const longDate = new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric', year: 'numeric' })
const fullDate = new Intl.DateTimeFormat('en', { dateStyle: 'long', timeStyle: 'short' })

/** "Edited just now", "Edited 5 min ago", "Edited yesterday", then a date. Empty for an unreadable time. */
export function edited(value: string, now = Date.now()) {
  const time = Date.parse(value)
  if (!Number.isFinite(time)) return ''
  const minutes = Math.max(0, Math.round((now - time) / 60_000))
  if (minutes < 1) return 'Edited just now'
  if (minutes < 60) return `Edited ${minutes} min ago`
  const hours = Math.round(minutes / 60)
  if (hours < 24) return `Edited ${hours}h ago`
  const days = Math.round(hours / 24)
  if (days === 1) return 'Edited yesterday'
  if (days < 7) return `Edited ${days} days ago`
  const date = new Date(time)
  return 'Edited ' + (date.getFullYear() === new Date(now).getFullYear() ? shortDate : longDate).format(date)
}

/** The full date and time for a card's tooltip, or undefined for an unreadable time. */
export function editedTitle(value: string) {
  const time = Date.parse(value)
  return Number.isFinite(time) ? 'Last edited ' + fullDate.format(new Date(time)) : undefined
}

/** The Home greeting for an hour of the day. */
export function greeting(now = Date.now()) {
  const hour = new Date(now).getHours()
  return hour < 5 ? 'Good evening' : hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening'
}
