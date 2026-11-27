<script lang="ts">
  import type { DocumentSnapshot } from '../api/workspace'
  let { snapshot }: { snapshot: DocumentSnapshot } = $props()
</script>

<div class="snapshot" lang="dv">
  <h3 dir="auto">{snapshot.title || 'ސުރުޚީއެއް ނެތް'}</h3>
  {#if snapshot.letter}
    <dl>
      <dt>ސިޓީގެ ބާވަތް</dt><dd>{snapshot.letter.variant === 'official' ? 'ރަސްމީ' : snapshot.letter.variant === 'personal' ? 'އަމިއްލަ' : snapshot.letter.variant}</dd>
      <dt>ފޮނުވާ ފަރާތް</dt><dd dir="auto">{snapshot.letter.sender}</dd>
      <dt>ލިބޭ ފަރާތް</dt><dd dir="auto">{snapshot.letter.recipient}</dd>
      <dt>ތާރީޚު</dt><dd>{snapshot.letter.letterDate}</dd>
      <dt>މައުޟޫޢު</dt><dd dir="auto">{snapshot.letter.subject}</dd>
    </dl>
  {/if}
  {#if snapshot.outline}
    <dl>
      <dt>ޕްލޮޓް</dt><dd class="text-preview" dir="auto">{snapshot.outline.plot}</dd>
      <dt>ޚުލާޞާ</dt><dd class="text-preview" dir="auto">{snapshot.outline.outline}</dd>
    </dl>
  {/if}
  <p class="text-preview" dir="auto">{snapshot.body}</p>
  {#if snapshot.letter?.closing}<p class="text-preview" dir="auto">{snapshot.letter.closing}</p>{/if}
  {#each snapshot.sections ?? [] as section (section.id)}
    <h4 dir="auto">{section.title}</h4>
    <p class="text-preview" dir="auto">{section.body}</p>
  {/each}
</div>
