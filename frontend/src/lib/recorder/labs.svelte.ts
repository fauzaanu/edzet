const key = 'edzet.labs.showInternalPlugins'

function readLabs() {
  try { return localStorage.getItem(key) === 'true' }
  catch { return false }
}

class Labs {
  private shown = $state(readLabs())

  get showInternalPlugins() { return this.shown }
  set showInternalPlugins(value: boolean) {
    this.shown = value
    try { localStorage.setItem(key, String(value)) }
    catch { /* Keep the session preference when storage is unavailable. */ }
  }
}

export const labs = new Labs()
