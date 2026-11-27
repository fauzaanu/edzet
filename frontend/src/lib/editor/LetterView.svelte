<script lang="ts">
  import { LetterVariant } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import ThaanaEditor from './ThaanaEditor.svelte'

  const fields = [
    { key: 'sender', label: 'ފޮނުވާ ފަރާތް' },
    { key: 'recipient', label: 'ލިބޭ ފަރާތް' },
    { key: 'letterDate', label: 'ތާރީޚު' },
    { key: 'subject', label: 'މައުޟޫޢު' },
    { key: 'closing', label: 'ނިންމުން' },
  ] as const
  const variants = [
    { value: LetterVariant.LetterOfficial, label: 'ރަސްމީ' },
    { value: LetterVariant.LetterPersonal, label: 'އަމިއްލަ' },
  ] as const
</script>

{#if editor.draft?.letter}
  {@const letter = editor.draft.letter}
  <div class="letter-fields">
    <div class="letter-property">
      <span class="property-name">ބާވަތް</span>
      <div class="property-options" role="group" aria-label="ބާވަތް">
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
  <ThaanaEditor value={editor.draft.document.body} oninput={body => editor.editDocument({ body })} label="ސިޓީގެ މައިގަނޑު" />
{/if}
