<script lang="ts">
  import { LetterVariant } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import ThaanaEditor from './ThaanaEditor.svelte'

  const fields = [
    { key: 'sender', label: 'ފޮނުވާ ފަރާތް' },
    { key: 'recipient', label: 'ލިބޭ ފަރާތް' },
    { key: 'subject', label: 'މައުޟޫޢު' },
    { key: 'closing', label: 'ނިންމުން' },
  ] as const
</script>

{#if editor.draft?.letter}
  {@const letter = editor.draft.letter}
  <div class="letter-fields">
    <label>ބާވަތް
      <select value={letter.variant} onchange={event => editor.editLetter({ variant: event.currentTarget.value as LetterVariant })}>
        <option value={LetterVariant.LetterOfficial}>ރަސްމީ</option>
        <option value={LetterVariant.LetterPersonal}>އަމިއްލަ</option>
      </select>
    </label>
    <label>ތާރީޚު
      <input type="date" value={letter.letterDate} oninput={event => editor.editLetter({ letterDate: event.currentTarget.value })} />
    </label>
    {#each fields as { key, label }}
      <label>{label}
        <input lang="dv" dir="auto" value={letter[key]} oninput={event => editor.editLetter({ [key]: event.currentTarget.value })} />
      </label>
    {/each}
  </div>
  <ThaanaEditor value={editor.draft.document.body} oninput={body => editor.editDocument({ body })} label="ސިޓީގެ މައިގަނޑު" />
{/if}
