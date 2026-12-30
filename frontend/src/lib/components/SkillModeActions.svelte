<script lang="ts">
  import { allSkills, noSkills, type SkillSelection } from '../ai/skillsManager'
  import Button from '../ui/Button.svelte'
  import StableText from '../ui/StableText.svelte'
  import copy from '../ui/chatOptions.json'

  let { auto, disabled, onchange }: {
    auto: boolean
    disabled: boolean
    onchange: (selection: SkillSelection) => void
  } = $props()
</script>

<div class="subhead">
  <p class="hint">
    <StableText text={auto ? copy.autoHint : copy.manualHint} reserve={[copy.manualHint, copy.autoHint]} />
  </p>
  <div class="quick">
    <Button variant="ghost" size="sm" title="Load every skill for this chat"
      disabled={auto || disabled} onclick={() => onchange(allSkills())}>{copy.all}</Button>
    <Button variant="ghost" size="sm" title="Load no skills for this chat"
      disabled={auto || disabled} onclick={() => onchange(noSkills())}>{copy.none}</Button>
  </div>
</div>

<style>
  .subhead {
    display: flex;
    flex: none;
    align-items: center;
    justify-content: space-between;
    gap: var(--ui-spacing);
  }
  .hint { margin: 0; min-inline-size: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.4; }
  .quick { display: flex; gap: 2px; flex: none; }
</style>
