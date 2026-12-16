/** Live desktop signals contain navigation coordinates, never the full call. */
export interface LiveAction {
  callId: string
  toolName: string
  runId?: string
  status: 'Running' | 'Done' | 'Failed'
  scope: { projectId?: string; documentId?: string }
  arguments?: string
}

const labels: Record<string, string> = {
  browser_status: 'Check browser',
  browser_open: 'Open browser tab',
  browser_navigate: 'Navigate to page',
  browser_act: 'Interact with page',
  browser_snapshot: 'Read page',
  browser_evaluate: 'Inspect page',
  browser_wait_for: 'Wait for page',
  browser_download: 'Download file',
  browser_close: 'Close browser tab',
  batch: 'Update workspace',
  orchestrator_capabilities: 'Check available agents',
  search_tools: 'Find tools',
  read_chat_thread: 'Read conversation',
  get_mcp_context: 'Check workspace',
  read_range: 'Read cells',
  write_range: 'Edit cells',
  edit_document_blocks: 'Edit document',
  get_document_blocks: 'Read document blocks',
}

/** Keep arguments and third-party identifiers out of the workspace label. */
export function actionLabel(name: string): string {
  const key = name.replace(/^edzet_/, '')
  if (key.startsWith('plugin_') || !/^[a-z][a-z0-9_]{0,63}$/.test(key)) return 'Run plugin tool'
  const label = labels[key] ?? key.replace(/^get_/, 'read_').replaceAll('_', ' ')
  return label[0].toUpperCase() + label.slice(1)
}
