<script lang="ts">
  import { Check, CircleAlert, CloudUpload, Ellipsis, FileDown, History, MessageSquare, PanelRight, Type } from '@lucide/svelte'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  export type Panel = 'project' | 'typography' | 'style' | 'glossary' | 'references' | 'templates' | 'contentTypes' | 'export' | 'revision' | 'settings' | 'setup' | 'more'
  let { onopen, tree, chat, ontree, onchat, active }: {
    onopen: (panel: Panel) => void
    tree: boolean
    chat: boolean
    ontree: () => void
    onchat: () => void
    active: boolean
  } = $props()
  let saveLabel = $derived(editor.conflict || editor.error ? 'ރައްކާކުރުމުގައި މައްސަލައެއް'
    : editor.saving ? 'ރައްކާކުރަނީ…' : editor.dirty ? 'ރައްކާނުކުރެވޭ' : 'ރައްކާކުރެވިއްޖެ')
  const SaveIcon = $derived(editor.conflict || editor.error ? CircleAlert : editor.saving || editor.dirty ? CloudUpload : Check)
</script>

<header class="masthead">
  <button class="icon ghost" onclick={ontree} aria-label="މަސައްކަތު ޖާގައިގެ ސައިޑްބާ" title="މަސައްކަތު ޖާގައިގެ ސައިޑްބާ" aria-pressed={tree}>
    <PanelRight size={16} strokeWidth={1.75} />
  </button>
  <div class="breadcrumb">
    <button class="ghost" onclick={() => onopen('project')} title="ޕްރޮޖެކްޓް ނުވަތަ ލިޔުން ބަދަލުކުރޭ" aria-label="ޕްރޮޖެކްޓް ނުވަތަ ލިޔުން ބަދަލުކުރޭ">
      <bdi>{studio.project?.name ?? 'ދިވެސް'}</bdi>
    </button>
    {#if active}
      <span class="crumb-divider" aria-hidden="true">/</span>
      <bdi class="document-crumb">{studio.document?.title || 'ސުރުޚީއެއް ނެތް'}</bdi>
    {/if}
  </div>
  <nav class="masthead-actions" aria-label="ސްޓޫޑިއޯ އާލާތްތައް">
    {#if active}
      <span class="save-status" title={saveLabel} role="status">
        <SaveIcon size={15} strokeWidth={1.75} />
        <span class="sr-only">{saveLabel}</span>
      </span>
    {/if}
    {#if !active}
      <button class="ghost" title="ޕްރޮޖެކްޓުގެ ބަހުރުވަ" onclick={() => onopen('style')}>ބަހުރުވަ</button>
    {/if}
    <button class="icon ghost" title="އަކުރުގެ ސިފަ" aria-label="އަކުރުގެ ސިފަ" onclick={() => onopen('typography')}>
      <Type size={16} strokeWidth={1.75} />
    </button>
    <button class="ghost" title="Markdown، Word، PDF ނުވަތަ HTML އަށް ރައްކާކުރުން ނުވަތަ ޕްރިންޓްކުރުން" aria-label="ރައްކާކުރުން ނުވަތަ އެކްސްޕޯޓް" disabled={!active} onclick={() => onopen('export')}>
      <FileDown size={16} strokeWidth={1.75} /><span class="action-label">އެކްސްޕޯޓް</span>
    </button>
    <button class="icon ghost" title="ބަދަލުތަކުގެ ތާރީޚު" aria-label="ބަދަލުތަކުގެ ތާރީޚު" disabled={!active} onclick={() => onopen('revision')}>
      <History size={16} strokeWidth={1.75} />
    </button>
    <button class="icon ghost" title="އިތުރު އާލާތްތައް" aria-label="އިތުރު އާލާތްތައް" onclick={() => onopen('more')}>
      <Ellipsis size={16} strokeWidth={1.75} />
    </button>
    <button class="ghost" title="ޗެޓް ސައިޑްބާ ދައްކާ/ފޮރުވާ" aria-label="ޗެޓް ސައިޑްބާ" onclick={onchat} aria-pressed={chat}>
      <MessageSquare size={16} strokeWidth={1.75} /><span class="action-label">ޗެޓް</span>
    </button>
  </nav>
</header>
