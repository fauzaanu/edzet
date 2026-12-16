const key = 'edzet.files-view'
export const fileViewOptions = {
  focus: 'Focus on active files',
  compact: 'Compact rows',
  summary: 'Show project counts',
  types: 'Show file types',
}
type FileView = Record<keyof typeof fileViewOptions, boolean>

export function loadFileView(): FileView {
  const view = { focus: false, compact: false, summary: true, types: true }
  try {
    const saved = JSON.parse(localStorage.getItem(key) ?? 'null')
    for (const option of Object.keys(view) as (keyof FileView)[]) {
      if (typeof saved?.[option] === 'boolean') view[option] = saved[option]
    }
  } catch { /* Storage may be unavailable. */ }
  return view
}

export function saveFileView(view: FileView) {
  try { localStorage.setItem(key, JSON.stringify(view)) } catch { /* Session only. */ }
}
