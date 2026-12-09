<script lang="ts">
  // The document stylesheet and named styles for rich content on screen,
  // scoped to elements that hold it so app chrome is never touched.
  import { documentCSS } from '../docmodel/assets'
  import { layoutCSS } from '../docmodel/css'
  import { richParse, type RichContext } from '../markdown'

  let { context }: { context: RichContext } = $props()
  // Layout CSS depends on the layout and base fonts only, never on the body.
  const css = $derived.by(() => {
    void context
    const base = documentCSS.replace('@layer ez-base, ez-layout;', '')
    return '@layer ez-base, ez-layout;\n@scope (.ez-rich) {\n' + base + '\n' + layoutCSS(richParse('', context).resolved) + '}\n'
  })
</script>

{@html '<style>' + css.replaceAll('</', '<\\/') + '</style>'}
