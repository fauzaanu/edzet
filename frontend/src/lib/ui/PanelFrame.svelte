<!-- Keep all four seams above panel content and independent of the header material. -->
<span class="ui-panel-frame" aria-hidden="true"></span>

<style>
  .ui-panel-frame {
    position: absolute;
    inset: 0;
    z-index: var(--z-rail);
    pointer-events: none;
    border: 1px solid var(--chrome-bezel);
    box-shadow: var(--ui-chrome-shadow);
  }
  @media (forced-colors: active) {
    .ui-panel-frame { border-color: CanvasText; box-shadow: none; }
  }
  @media print { .ui-panel-frame { display: none; } }
</style>
