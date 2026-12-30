<script lang="ts">
  const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
  const mod = mac ? '⌘' : 'Ctrl+'
  const groups: { title: string; items: [string, string][] }[] = [
    { title: 'Move and select', items: [
      ['Arrow keys', 'Move one cell (in a right-to-left sheet, left moves towards later columns)'],
      [`${mod}Arrow`, 'Jump to the edge of the data'],
      ['Shift+Arrow', 'Extend the selection'],
      ['Tab / Shift+Tab', 'Next or previous cell, inside a selection too'],
      ['Enter / Shift+Enter', 'Cell below or above'],
      ['Home / End', 'Start or end of the row'],
      [`${mod}Home / ${mod}End`, 'First cell, or the last used cell'],
      [`${mod}Space`, 'Select the whole column'],
      ['Shift+Space', 'Select the whole row'],
      [`${mod}A`, 'Select all'],
    ] },
    { title: 'Edit', items: [
      ['Type', 'Replace the cell'],
      ['F2 or double-click', 'Edit the cell'],
      ['Enter / Tab', 'Save the cell and move'],
      [`${mod}Enter`, 'Write the input into every selected cell'],
      ['Alt+Enter', 'New line in a cell'],
      ['Escape', 'Cancel the edit'],
      ['Delete', 'Clear the selected cells'],
      [`${mod}D / ${mod}R`, 'Fill down or right'],
      [`${mod}C / ${mod}X / ${mod}V`, 'Copy, cut and paste (tab-separated)'],
      [`${mod}Z / ${mod}Shift+Z`, 'Undo and redo'],
    ] },
    { title: 'Format and tools', items: [
      [`${mod}B / ${mod}I / ${mod}U`, 'Bold, italic, underline'],
      [`${mod}F`, 'Find and replace'],
      [`${mod}P`, 'Print'],
      [`${mod}/`, 'These shortcuts'],
    ] },
  ]
</script>

<div class="shortcuts">
  {#each groups as group (group.title)}
    <section>
      <h3>{group.title}</h3>
      <dl>
        {#each group.items as [keys, action] (keys)}
          <dt><kbd dir="ltr">{keys}</kbd></dt><dd>{action}</dd>
        {/each}
      </dl>
    </section>
  {/each}
</div>

<style>
  .shortcuts { display: grid; gap: 16px; }
  h3 { margin: 0 0 6px; font-size: var(--fs-13); color: var(--muted); }
  dl { display: grid; grid-template-columns: max-content 1fr; gap: 6px 16px; margin: 0; }
  dt, dd { margin: 0; font-size: var(--fs-13); }
  kbd { font-family: var(--mono-font); font-size: var(--fs-12); padding: 1px 6px; border-radius: var(--r-option); background: var(--hover); }
</style>
