<script lang="ts">
  // The document stylesheet and named styles for rich content on screen,
  // scoped to elements that hold it so app chrome is never touched.
  import { documentCSS } from '../docmodel/assets'
  import { layoutCSS } from '../docmodel/css'
  import { richParse, type RichContext } from '../markdown'
  import { editorTypeCSS } from './documentType'

  let { context, editorId, classic = false }: { context: RichContext; editorId?: string; classic?: boolean } = $props()
  // Layout CSS depends on the layout and base fonts only, never on the body.
  const css = $derived.by(() => {
    const resolved = richParse('', context).resolved
    const editor = editorId ? editorTypeCSS(resolved, editorId, classic) : ''
    if (classic) return editor
    const base = documentCSS.replace('@layer ez-base, ez-layout;', '')
    const scope = editorId ? '.writing-body[aria-describedby="' + editorId + '"]' : '.ez-rich'
    return '@layer ez-base, ez-layout;\n@scope (' + scope + ') {\n' + base + '\n' + layoutCSS(resolved) + '}\n' + editor
  })
</script>

{@html '<style>' + css.replaceAll('</', '<\\/') + '</style>'}
