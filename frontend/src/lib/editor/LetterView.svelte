<script lang="ts">
  import { t } from '../i18n.svelte'
  import { LetterVariant } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import ThaanaEditor from './ThaanaEditor.svelte'

  const fields = $derived([
    { key: 'sender', label: t('sender') },
    { key: 'recipient', label: t('recipient') },
    { key: 'letterDate', label: t('date') },
    { key: 'subject', label: t('subject') },
    { key: 'closing', label: t('closing') },
  ] as const)
  const variants = $derived([
    { value: LetterVariant.LetterOfficial, label: t('official') },
    { value: LetterVariant.LetterPersonal, label: t('personal') },
  ] as const)
</script>

{#if editor.draft?.letter}
  {@const letter = editor.draft.letter}
  <div class="letter-fields">
    <div class="letter-property">
      <span class="property-name">{t('type')}</span>
      <div class="property-options" role="group" aria-label={t('type')}>
        {#each variants as { value, label }}
          <button type="button" class="ghost" aria-pressed={letter.variant === value}
            onclick={() => editor.editLetter({ variant: value })}>{label}</button>
        {/each}
      </div>
    </div>
    {#each fields as { key, label }}
      <label>{label}
        {#if key === 'letterDate'}
          <input type="date" value={letter.letterDate} oninput={event => editor.editLetter({ letterDate: event.currentTarget.value })} />
        {:else}
          <input lang="dv" dir="auto" value={letter[key]} oninput={event => editor.editLetter({ [key]: event.currentTarget.value })} />
        {/if}
      </label>
    {/each}
  </div>
  <ThaanaEditor value={editor.draft.document.body} oninput={body => editor.editDocument({ body })} label={t('letterBody')} />
{/if}
