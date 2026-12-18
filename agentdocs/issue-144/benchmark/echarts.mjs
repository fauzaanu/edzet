import { init, use } from 'echarts/core'
import { GridComponent, TitleComponent } from 'echarts/components'
import { LineChart, BarChart } from 'echarts/charts'
import { CanvasRenderer, SVGRenderer } from 'echarts/renderers'
import { CHART_COLORS } from './chart'

use([GridComponent, TitleComponent, LineChart, BarChart, CanvasRenderer, SVGRenderer])
export function start(target, kind, data, renderer) {
  const chart = init(target, undefined, { renderer, width: 840, height: 480 })
  function edit(next) {
    chart.setOption({
      animation: false, color: CHART_COLORS,
      title: { text: 'އަދަދު · Daily observations', left: 'center' },
      grid: { top: 54, bottom: 42, left: 75, right: 26 },
      xAxis: { type: 'category', data: next.labels, axisLabel: { interval: 1999 } },
      yAxis: { type: 'value' },
      series: next.series.map(s => ({
        name: s.name, data: s.values, type: kind === 'column' ? 'bar' : 'line',
        silent: true, showSymbol: false, progressive: 0, sampling: 'none',
      })),
    })
  }
  edit(data)
  return { edit, dispose() { chart.dispose() } }
}
