<script lang="ts">
  import { ArrowDownLeft, Languages, Sparkles } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { providers, type AIChoice, type HarnessId } from '../ai/providers'
  import { assistant } from '../stores/assistant.svelte'
  import type { SelectionAction } from '../ai/InlineReview.svelte'
  import { t } from '../i18n.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { registerLabels } from './registers'

  let { pending, onrun }: { pending: boolean; onrun: (action: SelectionAction, choice?: AIChoice) => void } = $props()

  const languages = ['Dhivehi', 'English'] as const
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

  function submit(event: SubmitEvent) {
    event.preventDefault()
    if (prompt.trim()) rewrite(prompt.trim())
  }
</script>

<form class="prompt" onsubmit={submit}>
  <Sparkles size={15} strokeWidth={1.75} />
  <input bind:this={input} bind:value={prompt} type="text" spellcheck="false" autocomplete="off"
    aria-label="Ask AI to edit this selection" placeholder="Ask AI to edit this selection…" />
  <button class="primary icon" type="submit" aria-label="Run" title="Run (Enter)" disabled={!prompt.trim() || pending}
    onmousedown={event => event.preventDefault()}>
    <ArrowDownLeft size={14} />
  </button>
</form>
<div class="ai-choices" role="group" aria-label="Provider and model">
  <select aria-label="Provider" value={harness ?? ''} disabled={pending || !harness}
    onchange={event => { provider = event.currentTarget.value as HarnessId; model = undefined }}>
    {#if !harness}<option value="">Provider</option>{/if}
    {#each providers.filter(item => assistant.available(item.id)) as item (item.id)}
      <option value={item.id}>{item.label}</option>
    {/each}
  </select>
  <select aria-label="Model" value={selected} disabled={pending || !harness}
    onchange={event => { model = event.currentTarget.value }}>
    <option value="">Default</option>
    {#each harness ? assistant.modelChoices(harness) : [] as item (item.id)}
      <option value={item.id}>{item.id}</option>
    {/each}
  </select>
</div>
<div class="quick-actions">
  <div class="action-group" role="group" aria-label="Rewrite in style">
    <span>Rewrite in style</span>
    <div class="choices">
      {#each Object.values(registerLabels) as label (label)}
        {@const register = t(label, 'dv')}
        <button class="ghost" type="button" lang="dv" dir="rtl" title={t(label, 'en')}
          aria-disabled={pending} onmousedown={event => event.preventDefault()}
          onclick={() => rewrite('Rewrite the selection in Dhivehi Thaana using the ' + register +
            ' (' + t(label, 'en') + ') register. Use this register in place of the document’s default style.')}>{register}</button>
      {/each}
      {#each profiles as profile (profile.id)}
        {@const label = registerLabels[profile.register]}
        <button class="ghost" type="button" dir="auto" title={label ? t(label, 'en') : undefined}
          aria-disabled={pending} onmousedown={event => event.preventDefault()}
          onclick={() => rewrite('Rewrite the selection using the style profile ' + profile.name +
            ', in place of the document’s default style.' + (label ? ' Use the Dhivehi register ' + t(label, 'dv') +
            ' (' + t(label, 'en') + ').' : '') + (profile.instructions.trim() ? '\n' + profile.instructions : ''))}>
          {profile.name}
        </button>
      {/each}
    </div>
  </div>
  <div class="action-group" role="group" aria-label="Translate">
    <span>Translate</span>
    <div class="choices">
      {#each languages as language (language)}
        <button class="ghost" type="button" aria-disabled={pending} onmousedown={event => event.preventDefault()}
          onclick={() => run({ action: 'translate', language, instruction: 'Translate the selection to ' + language + '.' })}>
          <Languages size={14} strokeWidth={1.75} /> To {language}
        </button>
      {/each}
    </div>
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
