/** Live desktop signals contain navigation coordinates, never the full call. */
export interface LiveAction {
  callId: string
  toolName: string
  runId?: string
  status: 'Running' | 'Done' | 'Failed'
  scope: { projectId?: string; documentId?: string }
  arguments?: string
}
