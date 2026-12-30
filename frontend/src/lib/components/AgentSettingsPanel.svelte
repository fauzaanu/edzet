<script lang="ts">
  import Disclosure from '../ui/Disclosure.svelte'
  import StableText from '../ui/StableText.svelte'
  import { Button, IconButton, Input, Switch } from '../ui'
  import { RotateCcw } from '@lucide/svelte'
  import { settings } from '../stores/settings.svelte'
  import {
    AGENT_NUMERIC_FIELDS,
    agentSettingsResetPatch,
    buildAgentNumericPatch,
    countModifiedAgentSettings,
    displayAgentValue,
    type AgentNumericFieldSpec,
    type AgentNumericSettingKey,
    type AgentSettingsValues,
  } from '../studioView'
  import SettingsHeading from './SettingsHeading.svelte'

  let {
    valuesOverride,
    savingOverride,
    onsave,
  }: {
    valuesOverride?: AgentSettingsValues
    savingOverride?: boolean
    onsave?: (patch: Partial<AgentSettingsValues>) => void | Promise<unknown>
  } = $props()

  const uid = $props.id()

  const current = $derived<AgentSettingsValues>(valuesOverride ?? {
    aiMaxToolCallsMain: settings.appearance.aiMaxToolCallsMain,
    aiMaxToolCallsSubagent: settings.appearance.aiMaxToolCallsSubagent,
    aiMaxToolRounds: settings.appearance.aiMaxToolRounds,
    aiMaxConcurrentSubagents: settings.appearance.aiMaxConcurrentSubagents,
    aiMaxSubagentsPerChat: settings.appearance.aiMaxSubagentsPerChat,
    aiSubagentDefaultWaitMs: settings.appearance.aiSubagentDefaultWaitMs,
    aiSubagentMaxWaitMs: settings.appearance.aiSubagentMaxWaitMs,
    aiChatHistoryWindow: settings.appearance.aiChatHistoryWindow,
    aiMaxScheduledChain: settings.appearance.aiMaxScheduledChain,
    aiRunIdleTimeoutMinutes: settings.appearance.aiRunIdleTimeoutMinutes,
    aiToolTimeoutSeconds: settings.appearance.aiToolTimeoutSeconds,
    aiAllowSkillDiscovery: settings.appearance.aiAllowSkillDiscovery,
  })

  const saving = $derived(savingOverride ?? settings.saving)
  const modifiedCount = $derived(countModifiedAgentSettings(current))

  const toolFields = AGENT_NUMERIC_FIELDS.filter(field => field.group === 'tools')
  const subagentFields = AGENT_NUMERIC_FIELDS.filter(field => field.group === 'subagents')
  const chatFields = AGENT_NUMERIC_FIELDS.filter(field => field.group === 'chat')

  let notes = $state<Partial<Record<AgentNumericSettingKey, string>>>({})
  let drafts = $state<Partial<Record<AgentNumericSettingKey, string>>>({})

  async function persist(patch: Partial<AgentSettingsValues>) {
    if (Object.keys(patch).length === 0) return
    if (onsave) {
      await onsave(patch)
      return
    }
    await settings.save(patch)
  }

  function clearDraft(key: AgentNumericSettingKey) {
    const next = { ...drafts }
    delete next[key]
    drafts = next
  }

  function setNote(key: AgentNumericSettingKey, message: string) {
    const next = { ...notes }
    if (message) next[key] = message
    else delete next[key]
    notes = next
  }

  function inputValue(spec: AgentNumericFieldSpec): string {
    return drafts[spec.key] ?? String(displayAgentValue(spec, current[spec.key]))
  }

  function onInput(spec: AgentNumericFieldSpec, raw: string) {
    drafts = { ...drafts, [spec.key]: raw }
    const trimmed = raw.trim()
    if (!trimmed) {
      setNote(spec.key, `Enter a whole number between ${spec.min} and ${spec.max}.`)
      return
    }
    const parsed = Number(trimmed)
    if (!Number.isFinite(parsed) || !Number.isInteger(parsed)) {
      setNote(spec.key, `Enter a whole number between ${spec.min} and ${spec.max}.`)
      return
    }
    if (parsed < spec.min || parsed > spec.max) {
      setNote(spec.key, `Allowed range is ${spec.min}–${spec.max} ${spec.unit}.`)
      return
    }
    setNote(spec.key, '')
  }

  function commitField(spec: AgentNumericFieldSpec, raw: string) {
    const trimmed = raw.trim()
    clearDraft(spec.key)
    if (!trimmed) {
      setNote(spec.key, '')
      return
    }
    const parsed = Number(trimmed)
    const { patch, note } = buildAgentNumericPatch(spec, parsed, current)
    setNote(spec.key, note)
    if (Object.keys(patch).length === 0) return
    const changed = Object.entries(patch).some(([k, v]) => current[k as keyof AgentSettingsValues] !== v)
    if (changed) void persist(patch)
  }

  function resetAll() {
    notes = {}
    drafts = {}
    const patch = agentSettingsResetPatch(current)
    if (Object.keys(patch).length > 0) void persist(patch)
  }

  function isFieldModified(spec: AgentNumericFieldSpec): boolean {
    return displayAgentValue(spec, current[spec.key]) !== spec.defaultValue
  }

  function resetField(spec: AgentNumericFieldSpec) {
    clearDraft(spec.key)
    setNote(spec.key, '')
    const { patch } = buildAgentNumericPatch(spec, spec.defaultValue, current)
    if (Object.keys(patch).length > 0) void persist(patch)
  }
</script>

<section class="agent-settings" aria-label="Agents & Chat">
  <SettingsHeading title="Agents & Chat">
    <Button size="sm" class={['reset-btn', { modified: modifiedCount > 0 }]}
      title="Reset all Agent & Chat settings to defaults"
      aria-label="Reset to defaults"
      disabled={saving || modifiedCount === 0}
      onclick={resetAll}
    >
      <RotateCcw size={13} strokeWidth={1.75} aria-hidden="true" />
      <span>Reset to defaults</span>
      <span class="pill count">{modifiedCount}</span>
    </Button>
  </SettingsHeading>

  <p class="helper">
    Configure tool call limits, sub-agent parallelism, timeouts, and skill discovery. Changes take effect immediately for running and new chats.
  </p>

  <div class="group">
    <h3>Skill Discovery</h3>
    <div class="card">
      <div class="row toggle-row">
        <div class="meta">
          <div class="label-line">
            <span class="label" id={uid + '-skill-discovery'}>Allow agents to discover &amp; install skills</span>
            <span class="state-word" class:off={!current.aiAllowSkillDiscovery}>
              <StableText text={current.aiAllowSkillDiscovery ? 'Enabled' : 'Disabled'} reserve={['Enabled', 'Disabled']} />
            </span>
          </div>
          <p class="desc">
            Lets agents search offline Work Essentials and skills.sh, preview instructions, and install relevant skills into your user folder for specialized tasks.
          </p>
        </div>
        <div class="control">
          <Switch label="Allow agents to discover and install skills" aria-labelledby={uid + '-skill-discovery'}
            title="Allow agents to discover and install skills" disabled={saving}
            bind:checked={() => current.aiAllowSkillDiscovery, value => void persist({ aiAllowSkillDiscovery: value })} />
        </div>
      </div>
    </div>
  </div>

  {#snippet numericGroup(heading: string, fields: readonly AgentNumericFieldSpec[])}
    <div class="group">
      <h3>{heading}</h3>
      <div class="card">
        {#each fields as spec (spec.key)}
          {@const val = displayAgentValue(spec, current[spec.key])}
          {@const fieldId = uid + '-' + spec.key}
          {@const note = notes[spec.key]}
          {@const fieldChanged = isFieldModified(spec)}
          <div class="row" class:changed={fieldChanged} data-agent-setting={spec.key}>
            <div class="meta">
              <div class="label-line">
                <label class="label" for={fieldId}>{spec.label}</label>
                {#if spec.unlimitedZero}
                  <span class="pill" class:reserved={val !== 0}>Unlimited</span>
                {/if}
              </div>
              <p class="desc">{spec.description}</p>
              <Disclosure open={!!note} gap="3px">
                <p class="note" role="alert">{note ?? ''}</p>
              </Disclosure>
            </div>
            <div class="control numeric-control">
              <div class="input-wrap">
                <Input
                  id={fieldId}
                  type="number"
                  inputmode="numeric"
                  min={spec.min}
                  max={spec.max}
                  step="1"
                  aria-label={spec.label}
                  disabled={saving}
                  value={inputValue(spec)}
                  oninput={event => onInput(spec, event.currentTarget.value)}
                  onchange={event => commitField(spec, event.currentTarget.value)}
                  onblur={event => commitField(spec, event.currentTarget.value)}
                  onkeydown={event => { if (event.key === 'Enter') event.currentTarget.blur() }}
                />
                <span class="unit">{spec.unit}</span>
              </div>
              <IconButton size="sm"
                label={'Reset ' + spec.label}
                title={'Reset to default (' + spec.defaultValue + ' ' + spec.unit + ')'}
                disabled={saving || !fieldChanged}
                onclick={() => resetField(spec)}
              >
                <RotateCcw size={13} strokeWidth={1.75} aria-hidden="true" />
              </IconButton>
            </div>
          </div>
        {/each}
      </div>
    </div>
  {/snippet}

  {@render numericGroup('Tool Calls & Rounds', toolFields)}
  {@render numericGroup('Sub-agents', subagentFields)}
  {@render numericGroup('Chat, Schedules & Timeouts', chatFields)}
</section>

<style>
  .agent-settings {
    display: flex;
    flex-direction: column;
    gap: 16px;
    min-inline-size: 0;
  }
  .helper {
    margin: -8px 0 0;
    color: var(--muted);
    font-size: var(--fs-13);
    line-height: 1.5;
  }
  .agent-settings :global(.reset-btn) {
    background: var(--paper);
    color: var(--muted);
    box-shadow: var(--raise-1);
    gap: 6px;
  }
  .agent-settings :global(.reset-btn.modified:not(:disabled)) {
    color: var(--accent);
    background: var(--selection);
  }
  .agent-settings :global(.reset-btn.modified:hover:not(:disabled)) {
    filter: brightness(.97);
  }
  .agent-settings :global(.reset-btn .count) {
    min-inline-size: calc(2ch + 10px);
    font-variant-numeric: tabular-nums;
    justify-content: center;
    padding-inline: 5px;
  }
  .group {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-inline-size: 0;
  }
  h3 {
    margin: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
  }
  .card {
    gap: var(--ui-row-gap);
    display: flex;
    flex-direction: column;
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
    overflow: hidden;
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 12px 14px;
    min-inline-size: 0;
  }
  .row + .row {
    border-block-start: 1px solid var(--line);
  }
  .row.changed {
    background: color-mix(in srgb, var(--accent-solid) 4%, var(--paper));
  }
  .meta {
    display: flex;
    flex-direction: column;
    gap: 3px;
    flex: 1 1 auto;
    min-inline-size: 0;
  }
  .label-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 8px;
    min-inline-size: 0;
  }
  .label {
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .reserved { visibility: hidden; }
  .state-word {
    color: var(--accent);
    font-size: var(--fs-11);
    font-weight: 550;
    letter-spacing: .01em;
  }
  .state-word.off {
    color: var(--quiet);
  }
  .desc {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .note {
    margin: 2px 0 0;
    color: var(--accent);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .control {
    display: flex;
    flex: none;
    align-items: center;
    gap: 6px;
  }
  .input-wrap {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .input-wrap :global(input[type="number"]) {
    inline-size: 76px;
    min-block-size: var(--h-compact);
    padding-inline: 6px;
    text-align: center;
    font-variant-numeric: tabular-nums;
    color: var(--ink);
    background: var(--surface);
    border: 1px solid var(--field-line);
    border-radius: var(--r-control);
    outline: none;
    box-shadow: none;
  }
  .input-wrap :global(input[type="number"]:focus-visible) {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--field-line));
    background: var(--paper);
    box-shadow: none;
    outline: none;
  }
  .unit {
    min-inline-size: 40px;
    color: var(--quiet);
    font-size: var(--fs-12);
    white-space: nowrap;
  }

  @container preferences (max-width: 500px) {
    .row:not(.toggle-row) {
      flex-direction: column;
      align-items: stretch;
      gap: 10px;
    }
    .numeric-control {
      justify-content: flex-end;
    }
  }

  @media (max-width: 500px) {
    .row:not(.toggle-row) {
      flex-direction: column;
      align-items: stretch;
      gap: 10px;
    }
    .numeric-control {
      justify-content: flex-end;
    }
  }
</style>
