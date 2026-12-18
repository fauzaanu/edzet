import { View, parse, changeset } from 'vega'
import { CHART_COLORS } from './chart'

// Internal static grammar only. No loaders, user expressions or HTML tooltips.
const spec = {
  width: 740, height: 500, padding: 8,
  signals: [
    { name: 'anchor', value: 0, on: [{ events: 'pointerdown', update: 'clamp(x(), 0, width)' }] },
    { name: 'brush', value: [0, 0], on: [
      { events: '[pointerdown, window:pointerup] > window:pointermove!', update: '[anchor, clamp(x(), 0, width)]' },
      { events: 'dblclick', update: '[0, 0]' },
    ] },
  ],
  data: [{ name: 'rows' }],
  scales: [
    { name: 'x', type: 'linear', domain: [0, 9999], range: 'width' },
    { name: 'y', type: 'linear', domain: { data: 'rows', field: 'value' }, range: [100, 0] },
    { name: 'color', type: 'ordinal', domain: [0, 1, 2, 3], range: CHART_COLORS },
  ],
  axes: [{ orient: 'bottom', scale: 'x' }],
  marks: [{
    type: 'group',
    from: { facet: { name: 'panel', data: 'rows', groupby: 'series' } },
    encode: { enter: { y: { field: 'series', mult: 125 }, height: { value: 100 }, width: { signal: 'width' } } },
    axes: [{ orient: 'left', scale: 'y', tickCount: 3 }],
    marks: [
      { type: 'line', from: { data: 'panel' }, encode: { update: {
        x: { scale: 'x', field: 'i' }, y: { scale: 'y', field: 'value' },
        stroke: { scale: 'color', field: 'series' }, strokeWidth: { value: 1.5 },
      } } },
      { type: 'rect', encode: { update: {
        x: { signal: 'min(brush[0],brush[1])' }, x2: { signal: 'max(brush[0],brush[1])' },
        height: { value: 100 }, fill: { value: '#537fb7' }, fillOpacity: { value: 0.22 },
      } } },
    ],
  }],
}

const tuples = data => data.series.flatMap((s, series) => s.values.map((value, i) => ({ i, value, series })))
export async function start(target, kind, data) {
  const view = new View(parse(spec), { renderer: 'canvas', hover: false })
    .loader({ load() { throw Error('External loading disabled') } })
    .initialize(target)
  async function edit(next) {
    await view.change('rows', changeset().remove(() => true).insert(tuples(next))).runAsync()
  }
  await edit(data)
  return {
    edit, dispose() { view.finalize() },
    selection() { return view.signal('brush') },
    async brush() { await view.signal('brush', [170, 435]).runAsync() },
  }
}
