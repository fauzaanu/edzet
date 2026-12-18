<script>
  import ChartView from './ChartView.svelte'
  let { kind, initial } = $props()
  let data = $state.raw(initial)
  export function edit(next) { data = next }
</script>

<ChartView {data} type={kind} title="އަދަދު · Daily observations" />
