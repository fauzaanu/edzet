<script lang="ts">
  import { LetterVariant } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import ThaanaEditor from './ThaanaEditor.svelte'

  const fields = [
    { key: 'sender', label: 'Sender' },
    { key: 'recipient', label: 'Recipient' },
    { key: 'subject', label: 'Subject' },
  ] as const
</script>

{#if editor.draft?.letter}
  {@const letter = editor.draft.letter}
  <div class="letter-fields">
    <label>Letter
      <select value={letter.variant} onchange={event => editor.editLetter({ variant: event.currentTarget.value as LetterVariant })}>
        <option value={LetterVariant.LetterOfficial}>Official</option>
        <option value={LetterVariant.LetterPersonal}>Personal</option>
      </select>
    </label>
    <label>Date
      <input type="date" value={letter.letterDate} oninput={event => editor.editLetter({ letterDate: event.currentTarget.value })} />
    </label>
    {#each fields as { key, label }}
      <label>{label}
        <input lang="dv" dir="auto" value={letter[key]} oninput={event => editor.editLetter({ [key]: event.currentTarget.value })} />
      </label>
    {/each}
  </div>
  <ThaanaEditor value={editor.draft.document.body} oninput={body => editor.editDocument({ body })} label="Letter body" />
  <label>Closing
    <input lang="dv" dir="auto" value={letter.closing} oninput={event => editor.editLetter({ closing: event.currentTarget.value })} />
  </label>
{/if}
