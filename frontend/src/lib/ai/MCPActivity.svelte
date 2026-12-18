<script lang="ts">
  import {
    Bot, Check, ChevronRight, FilePen, FileText, Globe, Image, ListChecks, LoaderCircle, Plug, Search, SquareTerminal,
    Wrench, X,
  } from '@lucide/svelte'
  import type { Activity } from '../stores/assistant.svelte'
  import { describeTool, type ToolIcon } from './toolActivity'

  /** An Edzet MCP call keeps its exact name; a native tool call gets a label and its query, URL or command. */
  let { call }: { call: Extract<Activity, { kind: 'mcp' | 'tool' }> } = $props()

  const icons: Record<ToolIcon, typeof Wrench> = {
    web: Globe, fetch: Globe, search: Search, command: SquareTerminal, read: FileText, edit: FilePen, agent: Bot,
    plan: ListChecks, mcp: Plug, image: Image, tool: Wrench,
  }
  const native = $derived(call.kind === 'tool' ? describeTool(call.toolName, call.arguments) : null)
  const Icon = $derived(native ? icons[native.icon] : Wrench)
  /** Labels that are tool names stay in code type. */
  const codeLabel = $derived(!native || native.label === native.name || native.icon === 'mcp')
  const label = $derived(native?.label ?? call.toolName)
  const tooltip = $derived(native ? [native.name, native.detail].filter(Boolean).join(': ') : call.toolName)

  const id = $props.id()
  let open = $state(false)

  // Arguments arrive redacted. Mask secret-looking keys again so nothing
  // sensitive can surface even if an upstream redaction missed a field.
  const secretKey = /token|secret|password|passwd|api[-_]?key|authorization|bearer|cookie|credential/i

  type Row = { key: string; value: string }

  function redact(value: unknown): unknown {
    if (Array.isArray(value)) return value.map(redact)
    if (value && typeof value === 'object') {
      return Object.fromEntries(Object.entries(value).map(([key, item]) =>
        [key, secretKey.test(key) && item !== '' && item !== null ? '[redacted]' : redact(item)]))
    }
    return value
  }

  const hasArgs = $derived.by(() => {
    const source = call.arguments?.trim()
    if (!source) return false
    if (source[0] === '{' && source[source.length - 1] === '}' && source.slice(1, -1).trim() === '') return false
    return true
  })

  // Parse and redact tool arguments lazily only when this pill is expanded.
  const rows = $derived.by((): Row[] => {
    if (!open || !hasArgs) return []
    const source = call.arguments?.trim()
    if (!source) return []
    try {
      const parsed = redact(JSON.parse(source))
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        return Object.entries(parsed).map(([key, value]) => ({
          key, value: typeof value === 'string' ? value : JSON.stringify(value, null, 1).replace(/\n\s*/g, ' '),
        }))
      }
      return [{ key: 'value', value: JSON.stringify(parsed) }]
    } catch {
      return [{ key: 'input', value: source }]
    }
  })
</script>

<div class="call" class:open>
  <button type="button" class="pill-row" aria-expanded={hasArgs ? open : undefined}
    aria-controls={hasArgs ? id : undefined} disabled={!hasArgs}
    title={hasArgs ? tooltip + (open ? ' · Hide arguments' : ' · Show arguments') : tooltip}
    onclick={() => { if (hasArgs) open = !open }}>
    <Icon size={14} strokeWidth={1.8} aria-hidden="true" />
    {#if codeLabel}<code dir="ltr">{label}</code>{:else}<span class="label">{label}</span>{/if}
    {#if native?.detail}<span class="detail" dir="auto">{native.detail}</span>{/if}
    {#if call.status === 'Running'}
      <span class="status running"><LoaderCircle size={11} strokeWidth={2.4} class="spin" aria-hidden="true" />Running</span>
    {:else if call.status === 'Failed'}
      <span class="status failed"><X size={11} strokeWidth={2.6} aria-hidden="true" />Failed</span>
    {:else}
      <span class="status done"><Check size={11} strokeWidth={2.8} aria-hidden="true" />Done</span>
    {/if}
    {#if hasArgs}<span class="chevron" aria-hidden="true"><ChevronRight size={12} strokeWidth={2} /></span>{/if}
  </button>
  {#if open && rows.length}
    <dl {id} dir="ltr">
      {#each rows as row}
        <div><dt>{row.key}</dt><dd dir="auto">{row.value}</dd></div>
      {/each}
    </dl>
  {/if}
</div>

<style>
  .call {
    inline-size: fit-content;
    max-inline-size: 100%;
    min-inline-size: 0;
    border-radius: 8px;
    background: var(--surface);
    transition: background-color 120ms var(--ease);
  }
  .call.open { inline-size: min(100%, 560px); }
  .pill-row {
    inline-size: 100%;
    min-block-size: 28px;
    justify-content: flex-start;
    gap: 7px;
    padding: 0 6px 0 9px;
    border-radius: 8px;
    background: transparent;
    color: var(--muted);
  }
  .pill-row:hover:not(:disabled) { background: var(--hover); color: var(--ink); }
  .pill-row:disabled { color: var(--muted); }
  .pill-row:disabled :global(svg) { opacity: 1; }
  code {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: 12px;
    font-weight: 500;
  }
  .label { flex: none; color: var(--ink); font-size: 12px; font-weight: 500; }
  .detail {
    min-inline-size: 0;
    max-inline-size: 22rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: 12px;
    unicode-bidi: plaintext;
  }
  .status {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    flex: none;
    block-size: 18px;
    padding-inline: 5px 6px;
    margin-inline-start: 4px;
    border-radius: 5px;
    font-size: 11px;
    font-weight: 500;
  }
  .status.running { background: var(--accent-tint); color: var(--accent); }
  .status.done { background: var(--success-tint); color: var(--success); }
  .status.failed { background: var(--danger-tint); color: var(--danger); }
  .chevron { display: inline-flex; flex: none; color: var(--quiet); transition: transform 160ms var(--ease); }
  .open .chevron { transform: rotate(90deg); }
  .status :global(.spin) { animation: mcp-spin .8s linear infinite; }
  dl {
    margin: 0;
    padding: 2px 10px 8px 30px;
    display: grid;
    gap: 2px;
    max-block-size: 8rem;
    overflow: auto;
    font-family: var(--mono-font);
    font-size: 12px;
    line-height: 1.5;
  }
  dl div { display: grid; grid-template-columns: minmax(4rem, max-content) minmax(0, 1fr); gap: 12px; }
  dt { color: var(--quiet); }
  dd { margin: 0; color: var(--ink); white-space: pre-wrap; overflow-wrap: anywhere; text-align: start; }
  @keyframes mcp-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .status :global(.spin) { animation: none; }
    .chevron { transition: none; }
  }
</style>
