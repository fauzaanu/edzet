<script lang="ts">
  import { t } from '../i18n.svelte'
  import type { DocumentSnapshot } from '../api/workspace'
  let { snapshot }: { snapshot: DocumentSnapshot } = $props()
</script>

<div class="snapshot">
  <h3 dir="auto">{snapshot.title || t('untitled')}</h3>
  {#if snapshot.letter}
    <dl>
      <dt>{t('letterType')}</dt><dd>{snapshot.letter.variant === 'official' ? t('official') : snapshot.letter.variant === 'personal' ? t('personal') : snapshot.letter.variant}</dd>
      <dt>{t('sender')}</dt><dd dir="auto">{snapshot.letter.sender}</dd>
      <dt>{t('recipient')}</dt><dd dir="auto">{snapshot.letter.recipient}</dd>
      <dt>{t('date')}</dt><dd>{snapshot.letter.letterDate}</dd>
      <dt>{t('subject')}</dt><dd dir="auto">{snapshot.letter.subject}</dd>
    </dl>
  {/if}
  {#if snapshot.outline}
    <dl>
      <dt>{t('plot')}</dt><dd class="text-preview" dir="auto">{snapshot.outline.plot}</dd>
      <dt>{t('outline')}</dt><dd class="text-preview" dir="auto">{snapshot.outline.outline}</dd>
    </dl>
  {/if}
  <p class="text-preview" dir="auto">{snapshot.body}</p>
  {#if snapshot.letter?.closing}<p class="text-preview" dir="auto">{snapshot.letter.closing}</p>{/if}
  {#each snapshot.sections ?? [] as section (section.id)}
    <h4 dir="auto">{section.title}</h4>
    <p class="text-preview" dir="auto">{section.body}</p>
  {/each}
</div>
