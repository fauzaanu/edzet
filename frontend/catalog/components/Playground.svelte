<script lang="ts">
  import { Check, ChevronDown, FileText, History, MessageSquarePlus, Mic, Paperclip, Plus, RotateCcw, Search, Star } from '@lucide/svelte'
  import { Badge, Banner, Button, Checkbox, ColorInput, DropdownMenu, EmptyState, FileInput, IconButton,
    Input, ListRow, Modal, PanelFrame, PanelHeader, Popover, Radio, ScrollArea, SearchInput, Section, SegmentedControl,
    Select, Slider, Switch, Tabs, Textarea, Tooltip } from '$lib/ui'
  import { sizes, tones, variants, modalSizes, type Props } from '../props'
  import { choices, type Page } from '../catalog'
  import { dhivehi } from '../hosts.svelte'
  import ChatOptions from './ChatOptions.svelte'

  let { page, rtl, values = $bindable(), onreset }: { page: Page; rtl: boolean; values: Props; onreset: () => void } = $props()
  const labels: Partial<Record<Page, string>> = {
    Button: 'Primary', IconButton: 'Search', SearchInput: 'Search documents', Select: 'Draft', Slider: 'Opacity',
    ColorInput: 'Paper color', FileInput: 'Attachments', Switch: 'Show previews', Checkbox: 'Copy editing',
    Radio: 'Manual', SegmentedControl: 'Manual', Tabs: 'Draft', Badge: 'Connected', Banner: 'Changes saved',
    EmptyState: 'No documents yet', Modal: 'Rename document', Popover: 'Document options',
    DropdownMenu: 'File actions', Tooltip: 'Pin document', ChatOptions: 'Review spelling and punctuation.',
  }
  const icons = [Search, History, MessageSquarePlus, Paperclip, Mic]
  const iconLabels = ['Search', 'History', 'New chat', 'Attach file', 'Dictate']
  const typeScale = [
    ['Body small', 12, 400], ['Body medium', 14, 400], ['Body large', 15, 400], ['Label large', 12, 500],
    ['Title medium', 15, 600], ['Title large', 17, 600], ['Headline small', 18, 600],
    ['Headline medium', 22, 600], ['Headline large', 28, 600],
  ] as const

  const action = $derived(page === 'Button' || page === 'IconButton')
  const feedback = $derived(page === 'Badge' || page === 'Banner')
  const dir = $derived(rtl ? 'rtl' : 'ltr')
  const copy = (en: string, dv: string) => rtl ? dv : en
  const initial = $derived(copy(labels[page] ?? 'Field notes', dhivehi))
  const label = $derived(values.edit ?? initial)
  let files = $state<FileList>()
  let selectedRow = $state(0)
  let opened = $state(false)
  let title = $state('Field notes')
  let message = $state('')
  let active = $state(true)
  let layout = $state('grid')
  const options = $derived([
    { id: 'first', label, disabled: values.disabled },
    { id: 'second', label: ['Tabs', 'Select'].includes(page) ? copy('Reading', 'ކިޔުން') : copy('Auto', 'އޮޓޯ'), disabled: values.disabled },
    { id: 'third', label: copy('Archive', 'އަރުޝީފު'), disabled: true },
  ])
  const menu = $derived([
    { id: 'rename', label: copy('Rename', 'ނަން ބަދަލުކުރޭ') },
    { id: 'duplicate', label: copy('Duplicate', 'ކޮޕީ ކުރޭ') },
    { id: 'move', label: copy('Move to…', 'ބަދަލުކުރޭ'), disabled: true },
  ])
  const changeLabel = (value: string) => values.edit = value
  const result = (text: string) => message = text
  const clicked = (name: string) => result(name + ' ✓')
</script>

<div class="playground">
  <div class="preview" {dir} lang={rtl ? 'dv' : 'en'}>
    {#if page === 'Button'}
      <div class="row">
        <Button variant={values.variant} size={values.size} disabled={values.disabled} onclick={() => clicked(label)}>
          {#if values.extra}<Plus size={15} />{/if}{label}
        </Button>
        <Button variant="secondary" size={values.size} onclick={() => clicked('Secondary')}>{copy('Secondary', 'ދެވަނަ')}</Button>
        <Button variant="ghost" size={values.size} onclick={() => clicked('Quiet')}>{copy('Quiet', 'އަޑުމަޑު')}</Button>
        <Button variant="danger" size={values.size} onclick={() => clicked('Danger')}>{copy('Danger', 'ނުރައްކާ')}</Button>
      </div>
      <div class="row">
        <Button size={values.size} disabled>{copy('Disabled', 'ބޭނުން ނުކުރެވޭ')}</Button>
        <Button size={values.size} variant="ghost" aria-pressed={active} onclick={() => active = !active}>
          {#if active}<Check size={14} />{/if}{copy('Active', 'ހަރަކާތްތެރި')}
        </Button>
        <Button size={values.size} variant="danger solid" onclick={() => clicked('Delete')}>{copy('Delete', 'ފޮހެލާ')}</Button>
        <Button variant="plain" onclick={() => clicked('Plain')}>{copy('Plain', 'ސާދާ')}</Button>
      </div>
    {:else if page === 'IconButton'}
      <div class="row">
        {#each icons as Icon, i}
          {@const name = i ? iconLabels[i] : label}
          <IconButton label={name} size={values.size} variant={i ? 'ghost' : values.variant} disabled={values.disabled || i === 4}
            onclick={() => clicked(name)}><Icon size={16} /></IconButton>
        {/each}
      </div>
      <p>{label}</p>
    {:else if page === 'Input'}
      <Input label={copy('Document title', 'ލިޔުމުގެ ނަން')} placeholder={copy('Document title', 'ލިޔުމުގެ ނަން')} />
      <Input label="Name" disabled={values.disabled} bind:value={() => label, changeLabel} />
      <Input label="Unavailable field" placeholder={copy('Read only', 'ކިޔުމަށް އެކަނި')} disabled />
    {:else if page === 'SearchInput'}
      <SearchInput {label} disabled={values.disabled} bind:value={values.search} />
      {#if values.search}<p>{values.search}</p>{/if}
    {:else if page === 'Textarea'}
      <Textarea label="Notes" rows={values.rows} disabled={values.disabled} bind:value={() => label, changeLabel} />
    {:else if page === 'Select'}
      <Select label="View" {options} disabled={values.disabled} bind:value={values.selected} />
      <Select label="Grouped options" groups={[{ label: 'Views', options }]} disabled value="first" />
    {:else if page === 'ColorInput'}
      <div class="row"><ColorInput {label} disabled={values.disabled} bind:value={values.color} />{label}<code>{values.color}</code></div>
    {:else if page === 'FileInput'}
      <p>{label}</p><FileInput {label} disabled={values.disabled} multiple={values.multiple} bind:files />
      {#if files?.length}<output>{Array.from(files, file => file.name).join(', ')}</output>{/if}
    {:else if page === 'Slider'}
      <div class="row">{label}<Slider {label} disabled={values.disabled} min={0} max={100} step={5} bind:value={values.opacity} /><output>{values.opacity}%</output></div>
    {:else if page === 'SegmentedControl'}
      <SegmentedControl label="Mode" disabled={values.disabled} options={options.slice(0, 2)} value={values.selected} onchange={id => values.selected = id === 'first' ? 'first' : 'second'} />
      <SegmentedControl label="Layout" options={choices(['list', 'grid', 'map'])} value={layout} onchange={id => layout = id} />
      <SegmentedControl label="Unavailable" disabled options={options.slice(0, 2)} value="second" onchange={() => {}} />
    {:else if page === 'Checkbox'}
      <label class="row"><Checkbox disabled={values.disabled} bind:checked={values.checked} bind:indeterminate={values.mixed} />{label}</label>
      <label class="row"><Checkbox checked />{copy(dhivehi, 'Copy editing')}</label>
      <label class="row"><Checkbox />{copy('Citations', 'ޙަވާލާ')}</label>
    {:else if page === 'Switch'}
      <div class="row"><Switch {label} disabled={values.disabled} bind:checked={values.checked} />{label}</div>
      <div class="row"><Switch label="Show hidden files" bind:checked={values.extra} />{copy('Show hidden files', 'ފޮރުވިފައިވާ ފައިލްތައް')}</div>
    {:else if page === 'Radio'}
      {#each options as option}
        <label class="row"><Radio name="format" value={option.id} disabled={option.disabled} bind:group={values.selected} />{option.label}</label>
      {/each}
    {:else if page === 'Tabs'}
      <Tabs label="Document view" {options} bind:value={values.selected}>
        {#snippet children(id)}
          {#if id === 'first'}<ListRow onclick={() => clicked(label)}><FileText size={15} />{label}</ListRow>
          {:else}<EmptyState message={copy('No reading history', 'ހިސްޓަރީއެއް ނެތް')} />{/if}
        {/snippet}
      </Tabs>
    {:else if feedback}
      <div class:row={page === 'Badge'} class:stack={page === 'Banner'}>
        {#each [values.tone, ...tones.filter(item => item !== values.tone)] as item}
          {@const sample = item === values.tone ? label : ({
            neutral: 'Offline', accent: 'Syncing', success: 'Saved', warning: 'Pending', danger: 'Couldn’t save changes',
          })[item]}
          {#if page === 'Badge'}<Badge tone={item}>{sample}</Badge>{:else}<Banner tone={item}>{sample}</Banner>{/if}
        {/each}
      </div>
    {:else if page === 'EmptyState'}
      <EmptyState message={label}>
        <Button disabled={values.disabled} onclick={() => clicked('New document')}><Plus size={14} />{copy('New document', 'އާ ލިޔުމެއް')}</Button>
      </EmptyState>
    {:else if page === 'PanelFrame'}
      <div class="frame"><PanelFrame /><PanelHeader title={label} /></div>
    {:else if page === 'PanelHeader'}
      <PanelHeader title={label}><IconButton label="Search" disabled={values.disabled} onclick={() => values.extra = !values.extra}><Search size={16} /></IconButton></PanelHeader>
      {#if values.extra}<SearchInput label="Search documents" />{/if}
      <PanelHeader title={copy('Recent files', 'ފަހުގެ ފައިލްތައް')}><Badge>3</Badge></PanelHeader>
    {:else if page === 'Section'}
      <Section title={label}>
        {#snippet actions()}<Switch label="Show details" disabled={values.disabled} bind:checked={values.checked} />{/snippet}
        <p>{copy('Document', 'ލިޔުން')}</p>
      </Section>
      {#if values.checked}<Section title={copy('Last edited', 'ފަހު ބަދަލު')}><p>Today at 09:30</p></Section>{/if}
    {:else if page === 'ScrollArea' || page === 'ListRow'}
      <ScrollArea label="Documents" limit={page === 'ScrollArea' ? 'calc(3 * (var(--h-control) + var(--ui-spacing)))' : 'none'}>
        {#each [label, 'Project brief', 'Archive', dhivehi, 'Charts', 'Draft', 'Recent files'].slice(0, page === 'ScrollArea' ? 7 : 3) as name, i}
          <ListRow disabled={values.disabled || i === 2} aria-pressed={selectedRow === i} density={values.compact ? 'compact' : 'default'}
            onclick={() => selectedRow = i}><FileText size={15} /><bdi>{name}</bdi></ListRow>
        {/each}
      </ScrollArea>
    {:else if page === 'DropdownMenu'}
      <DropdownMenu {dir} {label} options={menu} onselect={id => result(menu.find(item => item.id === id)!.label)}>
        {#snippet trigger({ props })}<Button {...props} disabled={values.disabled}>{label}<ChevronDown size={14} /></Button>{/snippet}
      </DropdownMenu>
    {:else if page === 'Tooltip'}
      <div class="row">
        <Tooltip {label} disabled={values.disabled} text={label} aria-pressed={values.extra} onclick={() => values.extra = !values.extra}><Star size={16} /></Tooltip>
        <p>{label}</p>
      </div>
    {:else if page === 'Popover'}
      <Popover {label} disabled={values.disabled} triggerClass="secondary">
        {#snippet trigger()}{label}<ChevronDown size={14} />{/snippet}
        {#snippet children(close)}
          {#each menu as item}
            <ListRow disabled={item.disabled} onclick={() => { result(item.label); close() }}>{item.label}</ListRow>
          {/each}
        {/snippet}
      </Popover>
    {:else if page === 'Modal'}
      <div class="row"><Button disabled={values.disabled} onclick={() => opened = true}>{label}</Button></div>
      {#if opened}
        <Modal title={label} size={values.modalSize} onclose={() => opened = false}>
          <Input label="Document title" bind:value={title} />
          {#snippet footer()}
            <Button variant="ghost" onclick={() => opened = false}>{copy('Cancel', 'ކެންސަލް')}</Button>
            <Button variant="primary" onclick={() => { result(title); opened = false }}>{copy('Save', 'ސޭވް')}</Button>
          {/snippet}
        </Modal>
      {/if}
    {:else if page === 'ChatOptions'}
      <ChatOptions bind:values {label} />
    {:else if page === 'Typography'}
      {#each typeScale as [name, size, weight]}
        <div>
          <code dir="ltr">{name} · --fs-{size}</code>
          <div style:font-size={'var(--fs-' + size + ')'} style:font-weight={weight}>
            <bdi>{label}</bdi> · <bdi>{rtl ? 'Field notes' : dhivehi}</bdi>
          </div>
        </div>
      {/each}
    {/if}
    {#if message}<output>{message}</output>{/if}
  </div>

  <div class="properties">
    <Section title="Controls / Props">
      {#snippet actions()}
        <Button variant="ghost" size="xs" onclick={onreset}><RotateCcw size={13} />Reset</Button>
      {/snippet}
      <div class="form-grid">
        <label class:full={page === 'ChatOptions'}>{page === 'ChatOptions' ? 'Skill description' : ['Input', 'Textarea'].includes(page) ? 'Value' : 'Label'}
          <Input bind:value={() => label, changeLabel} />
        </label>
        {#if action}
          <label>Variant<Select options={choices(variants)} bind:value={values.variant} /></label>
          <label>Size<Select options={choices(sizes)} bind:value={values.size} /></label>
        {:else if feedback}
          <label>Tone<Select options={choices(tones)} bind:value={values.tone} /></label>
        {:else if page === 'Modal'}
          <label>Size<Select options={choices(modalSizes)} bind:value={values.modalSize} /></label>
        {:else if page === 'Textarea'}
          <label>Rows · {values.rows}<Slider min={2} max={8} bind:value={values.rows} /></label>
        {:else if page === 'SearchInput'}
          <label>Value<Input bind:value={values.search} /></label>
        {:else if page === 'ColorInput'}
          <label>Value<ColorInput bind:value={values.color} /></label>
        {:else if page === 'Slider'}
          <label>Value · {values.opacity}%<Slider min={0} max={100} step={5} bind:value={values.opacity} /></label>
        {:else if ['Select', 'SegmentedControl', 'Radio', 'Tabs'].includes(page)}
          <label>Selected<Select options={options.slice(0, 2).map(item => ({ ...item, disabled: false }))} bind:value={values.selected} /></label>
        {/if}
        {#if !feedback && page !== 'Typography' && page !== 'PanelFrame'}
          <div class="row"><Switch label="Disabled" bind:checked={values.disabled} />Disabled</div>
        {/if}
        {#if page === 'ChatOptions'}
          <div class="row"><Switch label="Empty skills" bind:checked={values.empty} />Empty skills</div>
        {/if}
        {#if page === 'Checkbox' || page === 'Switch'}
          <div class="row"><Switch label="Checked" bind:checked={values.checked} />Checked</div>
        {/if}
        {#if page === 'Checkbox'}
          <div class="row"><Switch label="Indeterminate" bind:checked={values.mixed} />Indeterminate</div>
        {:else if page === 'Button'}
          <div class="row"><Switch label="Leading icon" bind:checked={values.extra} />Leading icon</div>
        {:else if page === 'ListRow' || page === 'ScrollArea'}
          <div class="row"><Switch label="Compact" bind:checked={values.compact} />Compact</div>
        {:else if page === 'FileInput'}
          <div class="row"><Switch label="Multiple" bind:checked={values.multiple} />Multiple</div>
        {/if}
      </div>
    </Section>
  </div>
</div>

<style>
  .frame { position: relative; min-block-size: 10rem; background: var(--paper); }
  .frame > :global(.ui-header) {
    min-block-size: var(--h-workspace-header);
    padding-inline: var(--space-section);
    border-block-end: 1px solid var(--line);
  }
  .playground { display: flex; flex-direction: column; flex: 1; min-inline-size: 0; }
  .preview, .properties { padding: calc(var(--ui-spacing) * 2.5); overflow-wrap: anywhere; }
  .preview, .stack { display: flex; flex-direction: column; gap: var(--space-section); }
  .preview { flex: 1; justify-content: center; min-block-size: 13rem; }
  .preview :global(button:not(.icon, .switch)), .preview :global(.pill) {
    max-inline-size: 100%; white-space: normal; overflow-wrap: anywhere;
  }
  .preview :global(.pill) { block-size: auto; min-block-size: 20px; }
  .properties {
    background: var(--chrome); border-block-start: 1px solid var(--line);
    border-end-start-radius: var(--r-card); border-end-end-radius: var(--r-card);
  }
  .full { grid-column: 1 / -1; }
  .form-grid {
    display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 10.5rem), 1fr));
    align-items: end; gap: var(--space-section);
  }
  .row { display: flex; align-items: center; gap: var(--ui-spacing); flex-wrap: wrap; min-block-size: var(--h-control); }
  .properties .row, output, code { color: var(--muted); font-size: var(--fs-13); }
  .preview :global(.ui-choices) { max-inline-size: 100%; }
  .preview > :global(button) { align-self: flex-start; }
  .preview :global(.ui-slider) { flex: 1; }
</style>
