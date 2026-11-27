<script lang="ts">
  import { i18n, t } from '../i18n.svelte'
  import { Check, CircleAlert, CloudUpload, Ellipsis, FileDown, History, Languages, MessageSquare, PanelLeft, PanelRight, TextAlignStart, Type } from '@lucide/svelte'
  import { editor } from '../stores/editor.svelte'
  import { writingView } from '../editor/viewMode.svelte'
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
  let saveLabel = $derived(editor.conflict || editor.error ? t('saveError')
    : editor.saving ? t('saving') : editor.dirty ? t('unsaved') : t('saved'))
  const SidebarIcon = $derived(i18n.direction === 'rtl' ? PanelRight : PanelLeft)
  const directionLabel = $derived(t(writingView.direction === 'rtl' ? 'switchToLTR' : 'switchToRTL'))
  const SaveIcon = $derived(editor.conflict || editor.error ? CircleAlert : editor.saving || editor.dirty ? CloudUpload : Check)
</script>

<header class="masthead">
  <button class="icon ghost" onclick={ontree} aria-label={t('workspaceSidebar')} title={t('workspaceSidebar')} aria-pressed={tree}>
    <SidebarIcon size={16} strokeWidth={1.75} />
  </button>
  <div class="breadcrumb">
    <button class="ghost" onclick={() => onopen('project')} title={t('switchProjectDocument')} aria-label={t('switchProjectDocument')}>
      <bdi>{studio.project?.name ?? t('brand')}</bdi>
    </button>
    {#if active}
      <span class="crumb-divider" aria-hidden="true">/</span>
      <bdi class="document-crumb">{studio.document?.title || t('untitled')}</bdi>
    {/if}
  </div>
  <nav class="masthead-actions" aria-label={t('studioTools')}>
    {#if active}
      <span class="save-status" title={saveLabel} role="status">
        <SaveIcon size={15} strokeWidth={1.75} />
        <span class="sr-only">{saveLabel}</span>
      </span>
    {/if}
    {#if !active}
      <button class="ghost" title={t('projectRegister')} onclick={() => onopen('style')}>{t('register')}</button>
    {/if}
    <button class="ghost compact-toggle" type="button" aria-label={directionLabel} title={directionLabel}
      onclick={() => writingView.toggleDirection()}>
      <TextAlignStart size={15} strokeWidth={1.75} />
      <span dir="ltr">{writingView.direction === 'rtl' ? 'RTL' : 'LTR'}</span>
    </button>
    <button class="ghost compact-toggle" type="button" aria-label={t('switchLanguage')} title={t('switchLanguage')}
      onclick={() => i18n.toggle()}>
      <Languages size={15} strokeWidth={1.75} />
      <span lang={i18n.language === 'dv' ? 'en' : 'dv'}>{i18n.language === 'dv' ? 'EN' : 'ދވ'}</span>
    </button>
    <button class="icon ghost" title={t('typography')} aria-label={t('typography')} onclick={() => onopen('typography')}>
      <Type size={16} strokeWidth={1.75} />
    </button>
    <button class="ghost" title={t('exportFormats')} aria-label={t('saveOrExport')} disabled={!active} onclick={() => onopen('export')}>
      <FileDown size={16} strokeWidth={1.75} /><span class="action-label">{t('export')}</span>
    </button>
    <button class="icon ghost" title={t('history')} aria-label={t('history')} disabled={!active} onclick={() => onopen('revision')}>
      <History size={16} strokeWidth={1.75} />
    </button>
    <button class="icon ghost" title={t('moreTools')} aria-label={t('moreTools')} onclick={() => onopen('more')}>
      <Ellipsis size={16} strokeWidth={1.75} />
    </button>
    <button class="ghost" title={t('toggleChat')} aria-label={t('chatSidebar')} onclick={onchat} aria-pressed={chat}>
      <MessageSquare size={16} strokeWidth={1.75} /><span class="action-label">{t('chat')}</span>
    </button>
  </nav>
</header>
