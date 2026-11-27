<script lang="ts">
  import { ArrowDownLeft, Languages, Sparkles } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { providers, type AIChoice, type HarnessId } from '../ai/providers'
  import { assistant } from '../stores/assistant.svelte'
  import type { SelectionAction } from '../ai/InlineReview.svelte'
  import { languages, t } from '../i18n.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { registerLabels } from './registers'

  let { pending, onrun }: { pending: boolean; onrun: (action: SelectionAction, choice?: AIChoice) => void } = $props()

  let customLanguage = $state('')
  let prompt = $state('')
  let input: HTMLInputElement
  let provider = $state<HarnessId>()
  let model = $state<string>()
  let harness = $derived(provider ?? assistant.defaultProvider)
  let selected = $derived(model ?? (harness ? assistant.selectedModel(harness) : ''))
  $effect(() => { if (harness) void assistant.discover(harness) })
  const profiles = $derived(studio.styles.filter(profile => {
    const label = registerLabels[profile.register]
    return !label || profile.name !== t(label, 'dv') || !!profile.instructions.trim()
  }))

  onMount(() => input.focus({ preventScroll: true }))

  function run(action: SelectionAction) {
    if (!pending) onrun(action, harness ? { harness, model: selected } : undefined)
  }

  function rewrite(instruction: string) {
    run({ action: 'rewrite', instruction })
  }

  function translate(language: string) {
    if (language.trim()) run({ action: 'translate', language: language.trim() })
  }

  function submit(event: SubmitEvent) {
    event.preventDefault()
    if (prompt.trim()) rewrite(prompt.trim())
  }
</script>

<form class="prompt" onsubmit={submit}>
  <Sparkles size={15} strokeWidth={1.75} />
  <input bind:this={input} bind:value={prompt} type="text" spellcheck="false" autocomplete="off"
    aria-label={t('askSelectionAI')} placeholder={t('askSelectionAI')} dir="auto" />
  <button class="primary icon" type="submit" aria-label={t('run')} title={t('run') + ' (Enter)'} disabled={!prompt.trim() || pending}
    onmousedown={event => event.preventDefault()}>
    <ArrowDownLeft size={14} />
  </button>
</form>
<div class="ai-choices" role="group" aria-label={t('providerModel')}>
  <select aria-label={t('provider')} value={harness ?? ''} disabled={pending || !harness}
    onchange={event => { provider = event.currentTarget.value as HarnessId; model = undefined }}>
    {#if !harness}<option value="">{t('provider')}</option>{/if}
    {#each providers.filter(item => assistant.available(item.id)) as item (item.id)}
      <option value={item.id}>{item.label}</option>
    {/each}
  </select>
  <select aria-label={t('model')} value={selected} disabled={pending || !harness}
    onchange={event => { model = event.currentTarget.value }}>
    <option value="">{t('defaultModel')}</option>
    {#each harness ? assistant.modelChoices(harness) : [] as item (item.id)}
      <option value={item.id}>{item.id}</option>
    {/each}
  </select>
</div>
<div class="quick-actions">
  <div class="action-group" role="group" aria-label={t('rewriteStyle')}>
    <span>{t('rewriteStyle')}</span>
    <div class="choices">
      {#each Object.values(registerLabels) as label (label)}
        {@const register = t(label, 'dv')}
        <button class="ghost" type="button" title={register}
          aria-disabled={pending} onmousedown={event => event.preventDefault()}
          onclick={() => rewrite('Rewrite the selection in Dhivehi Thaana using the ' + register +
            ' (' + t(label, 'en') + ') register. Use this register in place of the document’s default style.')}>{t(label)}</button>
      {/each}
      {#each profiles as profile (profile.id)}
        {@const label = registerLabels[profile.register]}
        <button class="ghost" type="button" dir="auto" title={label ? t(label) : undefined}
          aria-disabled={pending} onmousedown={event => event.preventDefault()}
          onclick={() => rewrite('Rewrite the selection using the style profile ' + profile.name +
            ', in place of the document’s default style.' + (label ? ' Use the Dhivehi register ' + t(label, 'dv') +
            ' (' + t(label, 'en') + ').' : '') + (profile.instructions.trim() ? '\n' + profile.instructions : ''))}>
          {profile.name}
        </button>
      {/each}
    </div>
  </div>
  <div class="action-group" role="group" aria-label={t('translate')}>
    <span>{t('translate')}</span>
    <div class="choices">
      {#each languages as language (language.id)}
        <button class="ghost" type="button" lang={language.id} dir={language.dir} disabled={pending}
          onmousedown={event => event.preventDefault()} onclick={() => translate(language.translationTarget)}>
          {language.name}
        </button>
      {/each}
    </div>
    <form class="custom-language" onsubmit={event => { event.preventDefault(); translate(customLanguage) }}>
      <input bind:value={customLanguage} dir="auto" maxlength="80" autocomplete="off"
        placeholder={t('customLanguage')} aria-label={t('customLanguage')} />
      <button class="ghost icon" type="submit" aria-label={t('translate')} title={t('translate')}
        disabled={pending || !customLanguage.trim()} onmousedown={event => event.preventDefault()}><Languages size={15} /></button>
    </form>
  </div>
</div>

<style>
  .prompt { display: flex; align-items: center; gap: 6px; padding: 2px 2px 5px 6px; }
  .prompt :global(svg) { flex: none; }
  .prompt > :global(svg) { color: var(--accent); }
  .prompt input { flex: 1; inline-size: 100%; background: var(--paper); font-size: .875rem; }
  .prompt input:focus-visible { outline-offset: -2px; }
  .prompt button { inline-size: 27px; min-block-size: 27px; }
  .ai-choices { display: flex; gap: 6px; padding: 2px 6px; }
  .ai-choices select { min-inline-size: 0; max-inline-size: 60%; font-size: .8125rem; }
  .quick-actions { display: grid; gap: 8px; padding: 6px; overflow: auto; overscroll-behavior: contain; }
  .action-group { display: grid; gap: 4px; min-inline-size: 0; }
  .action-group > span { color: var(--quiet); font-size: .75rem; }
  .choices { display: flex; flex-wrap: wrap; gap: 4px; }
  .custom-language { display: flex; gap: 4px; }
  .custom-language input { flex: 1; min-inline-size: 0; font-size: .8125rem; }
  .choices button {
    justify-content: start;
    min-block-size: 24px;
    max-inline-size: 100%;
    padding: 2px 7px;
    border: 1px solid var(--line);
    border-radius: 6px;
    font-size: .8125rem;
    overflow-wrap: anywhere;
  }
</style>
