<script lang="ts">
  import { getContext, onMount } from 'svelte'
  import { frameRegistry, type RegisterFrame } from './chromeShader'

  // Place inside a positioned panel. The frame never sizes or intercepts its content.
  const register = getContext<RegisterFrame | undefined>(frameRegistry)
  let frame: HTMLSpanElement
  onMount(() => register?.(frame))
</script>

<span bind:this={frame} class="ui-panel-frame" aria-hidden="true"></span>

<style>
  .ui-panel-frame {
    position: absolute;
    inset: 0;
    z-index: var(--z-rail);
    pointer-events: none;
    border: 2px solid var(--chrome-bezel);
    border-image: var(--chrome-edge) 1;
    outline: 1px solid var(--line);
    outline-offset: -1px;
  }
  @media (forced-colors: active) {
    .ui-panel-frame { border-image: none; border-color: CanvasText; }
  }
  @media print { .ui-panel-frame { display: none; } }
</style>
