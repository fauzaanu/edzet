// Use the real Settings and Wails service with a deterministic, offline transport.
import { mount } from 'svelte'
import { setTransport } from '@wailsio/runtime'
import Settings from '../src/lib/components/SettingsView.svelte'
import ScriptRuntimesModal from '../src/lib/spreadsheets/ScriptRuntimesModal.svelte'
import '../src/app.css'

function custom(id, packageSpec, source) {
  return { id, name: id, packageSpec, source, custom: true, installed: true, approvedAt: '2026-01-01T00:00:00Z' }
}
function managed(id, version, curated, approved) {
  const libraries = curated.map(([name, version, description], i) => ({
    name, version, description, id: name.toLowerCase(), installed: i === 0,
  }))
  return { id, version, installed: true, ready: true, libraries: [...libraries, approved] }
}
const runtimes = [
  { id: 'go', version: '1.0-sandbox', builtin: true, installed: true, ready: true,
    libraries: ['math', 'strings', 'sort', 'strconv', 'regexp', 'json', 'stats'].map(name => ({ name, id: name, builtin: true })) },
  managed('python', '3.12.7', [
    ['NumPy', '2.1.3', 'N-dimensional arrays and numerical math.'],
    ['pandas', '2.2.3', 'DataFrames and tabular analysis.'],
    ['SciPy', '1.14.1', 'Scientific computing, optimization, and statistics.'],
    ['statsmodels', '0.14.4', 'Econometrics, regression, and time series.'],
    ['scikit-learn', '1.5.2', 'Machine learning and clustering.'],
    ['Polars', '1.14.0', 'Fast DataFrame expressions.'],
  ], custom('requests', 'requests==2.32.3', 'pypi')),
  managed('r', '4.4.2', [
    ['dplyr', '1.1.4', 'Data manipulation grammar.'],
    ['tidyr', '1.3.1', 'Tidying and reshaping tables.'],
    ['data.table', '1.16.2', 'High-performance tabular operations.'],
    ['lubridate', '1.9.3', 'Date and time handling.'],
    ['stringr', '1.5.1', 'String processing.'],
    ['jsonlite', '1.8.9', 'JSON encoding and decoding.'],
    ['MASS', '7.3-61', 'Modern applied statistics.'],
  ], custom('ggplot2', 'ggplot2', 'cran')),
]

window.calls = []
setTransport({
  async call(object, method, name, args) {
    if (object !== 0) return false
    const action = __METHODS__[args.methodID]
    if (!action) return []
    const [lang, spec] = args.args
    const rt = runtimes.find(rt => rt.id === lang)
    if (action !== 'GetScriptRuntimeStatus') window.calls.push([action, ...args.args])
    if (action === 'InstallCustomScriptLibrary') {
      if (window.hold) await new Promise(resolve => { window.release = resolve })
      if (window.fail) throw new Error('The registry is unavailable. Try again when you are online.')
      rt.libraries.push(custom(spec.split(/[=<>]/)[0], spec, lang === 'r' ? 'cran' : 'pypi'))
    } else if (action === 'RemoveScriptLibrary') {
      rt.libraries = rt.libraries.filter(lib => lib.id !== spec)
    } else if (action === 'RemoveScriptRuntime') {
      rt.ready = rt.installed = false
      rt.libraries = rt.libraries.filter(lib => !lib.custom).map(lib => ({ ...lib, installed: false }))
    }
    return structuredClone({ runtimes })
  },
})
const target = document.querySelector('#app')
target.className = 'app'
target.style.colorScheme = 'light'
const onclose = () => { window.closedPanel = true }
if (location.search === '?modal') mount(ScriptRuntimesModal, { target, props: { onclose } })
else mount(Settings, { target, props: { section: 'runtimes', onclose } })
