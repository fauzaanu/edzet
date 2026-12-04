<script lang="ts">
  import { ArrowDownLeft, Languages, Sparkles } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { providers, type AIChoice, type HarnessId } from '../ai/providers'
  import { assistant } from '../stores/assistant.svelte'
  import type { SelectionAction } from '../ai/InlineReview.svelte'
  import { translationLanguages, t } from '../i18n.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { addsInstructions, registers, tone } from './registers'

  let { pending, onrun }: { pending: boolean; onrun: (action: SelectionAction, choice?: AIChoice) => void } = $props()

  let customLanguage = $state('')
  let prompt = $state('')
  let input: HTMLInputElement
  let provider = $state<HarnessId>()
  let model = $state<string>()
  let harness = $derived(provider ?? assistant.defaultProvider)
  let selected = $derived(model ?? (harness ? assistant.selectedModel(harness) : ''))
  $effect(() => { if (harness) void assistant.discover(harness) })
  const profiles = $derived(studio.styles.filter(addsInstructions))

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
  <Sparkles size={16} strokeWidth={1.75} />
  <input bind:this={input} bind:value={prompt} type="text" spellcheck="false" autocomplete="off"
    aria-label={t('askSelectionAI')} placeholder={t('askSelectionAI')} dir="auto" />
  <button class="primary icon" type="submit" aria-label={t('run')} title={t('run') + ' (Enter)'} disabled={!prompt.trim() || pending}
    onmousedown={event => event.preventDefault()}>
    <ArrowDownLeft size={14} strokeWidth={1.75} />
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
      {#each registers as item (item.id)}
        <button class="ghost" type="button" title={'Rewrite in ' + item.tone}
          aria-disabled={pending} onmousedown={event => event.preventDefault()}
          onclick={() => rewrite('Rewrite the selection in ' + item.tone + ', keeping its language. ' +
            'Use this tone in place of the document’s default style.')}>{item.label}</button>
      {/each}
      {#each profiles as profile (profile.id)}
        {@const style = tone(profile.register)}
        <button class="ghost" type="button" dir="auto" title={style ? profile.name + ' · ' + style.label : profile.name}
          aria-disabled={pending} onmousedown={event => event.preventDefault()}
          onclick={() => rewrite('Rewrite the selection using the style profile ' + profile.name +
            ', in place of the document’s default style, keeping its language.' + (style ? ' Use ' + style.tone + '.' : '') +
            (profile.instructions.trim() ? '\n' + profile.instructions : ''))}>
          {profile.name}
        </button>
      {/each}
    </div>
  </div>
  <div class="action-group" role="group" aria-label={t('translate')}>
    <span>{t('translate')}</span>
    <div class="choices">
      {#each translationLanguages as language (language.id)}
        <button class="ghost" type="button" title={language.native} disabled={pending}
          onmousedown={event => event.preventDefault()} onclick={() => translate(language.name)}>
          {language.name}
        </button>
      {/each}
    </div>
    <form class="custom-language" onsubmit={event => { event.preventDefault(); translate(customLanguage) }}>
      <input bind:value={customLanguage} dir="auto" maxlength="80" autocomplete="off"
        placeholder={t('customLanguage')} aria-label={t('customLanguage')} />
      <button class="ghost icon" type="submit" aria-label={t('translate')} title={t('translate')}
        disabled={pending || !customLanguage.trim()} onmousedown={event => event.preventDefault()}><Languages size={15} strokeWidth={1.75} /></button>
    </form>
  </div>
</div>

<style>
  .prompt {
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 36px;
    padding: 2px 2px 2px 8px;
    border-radius: 9px;
    background: var(--surface);
  }
  .prompt:focus-within { box-shadow: var(--ring); }
  .prompt :global(svg) { flex: none; }
  .prompt > :global(svg) { color: var(--accent); }
  .prompt input { flex: 1; inline-size: 100%; min-block-size: 30px; padding-inline: 0; border: 0; background: transparent; }
  .prompt input:focus-visible { box-shadow: none; border-color: transparent; }
  .prompt button { inline-size: 28px; min-block-size: 28px; border-radius: 7px; }
  .ai-choices { display: flex; gap: 6px; padding: 8px 2px 4px; }
  .ai-choices select { flex: 1; min-inline-size: 0; max-inline-size: 60%; min-block-size: 28px; font-size: var(--fs-12); }
  .quick-actions { display: grid; gap: 10px; padding: 6px 2px 2px; overflow: auto; overscroll-behavior: contain; }
  .action-group { display: grid; gap: 6px; min-inline-size: 0; }
  .action-group > span { color: var(--quiet); font-size: var(--fs-12); font-weight: 500; }
  .choices { display: flex; flex-wrap: wrap; gap: 4px; }
  .custom-language { display: flex; gap: 4px; }
  .custom-language input { flex: 1; min-inline-size: 0; min-block-size: 28px; font-size: var(--fs-13); }
  .custom-language button { inline-size: 28px; min-block-size: 28px; }
  .choices button {
    justify-content: start;
    min-block-size: 26px;
    max-inline-size: 100%;
    padding: 2px 9px;
    border-radius: var(--r-chip);
    background: var(--surface);
    font-size: var(--fs-13);
    overflow-wrap: anywhere;
  }
  .choices button:hover:not(:disabled) { background: color-mix(in srgb, var(--ink) 7%, var(--surface)); }
</style>
