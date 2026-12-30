// The canonical plugin capabilities and which API method needs which one.
// Pure TypeScript, so the runtime and the Node tests share this table.

export const CANONICAL_PERMISSIONS = [
  'editor:read', 'editor:write', 'workspace:read', 'workspace:write', 'media:read', 'media:write',
  'ai:tools', 'ai:hooks', 'ui:css', 'ui:chrome', 'storage', 'network', 'ai:provider', 'voice:provider',
  'database', 'runtime:go', 'runtime:python', 'runtime:r',
] as const

export type PluginPermission = (typeof CANONICAL_PERMISSIONS)[number]

const grants: Record<string, string[]> = {
  'editor:read': ['editor.getActiveDocument', 'editor.getContent', 'editor.getSelection', 'editor.getSelections',
    'editor.getBlocks', 'editor.getActiveBlock', 'editor.getStats', 'document.getMeta', 'document.getAllMeta',
    // The open presentation and spreadsheet.
    'slides.getActiveSlide', 'slides.getSlides', 'sheets.getWorkbookSummary', 'sheets.getActiveSheet',
    'sheets.getSelectionRange', 'sheets.readRange'],
  'editor:write': ['editor.setContent', 'editor.replaceSelection', 'editor.insertAtCursor', 'editor.replaceRange',
    'editor.openDocument', 'editor.scrollToOffset', 'editor.scrollToHeading', 'editor.setDecorations',
    'editor.clearDecorations', 'editor.registerInputRule', 'document.setMeta', 'document.deleteMeta',
    // Suggesters and keymaps act on what the writer types.
    'editor.registerSuggester', 'editor.registerKeymap',
    'slides.insertSlide', 'slides.updateSlide', 'sheets.setCellValues'],
  'workspace:read': ['workspace.listDocuments', 'workspace.getDocument', 'workspace.listFolders', 'workspace.searchDocuments',
    'workspace.listRevisions', 'workspace.listTemplates', 'workspace.listDocumentKinds',
    // The read-only vault index. Go checks "workspace:read" again on every call, by the plugin's session.
    'index.query', 'index.getDocument', 'index.listFolders', 'links.getOutgoing', 'links.getBacklinks',
    'links.getUnresolved', 'links.getGraph', 'tags.list', 'tags.documentsByTag', 'tasks.list'],
  'workspace:write': ['workspace.createDocument', 'workspace.updateDocument', 'workspace.deleteDocument',
    'workspace.duplicateDocument', 'workspace.moveDocument', 'workspace.createFolder', 'workspace.renameFolder',
    'workspace.createRevision', 'workspace.applyTemplate', 'workspace.registerDocumentKind'],
  'media:read': ['workspace.listMedia', 'workspace.mediaUrl', 'index.listMedia'],
  'media:write': ['workspace.importMedia', 'workspace.deleteMedia'],
  'ai:tools': ['ai.registerTool', 'ai.registerInlineAction', 'ai.registerChatCommand', 'ai.registerContextProvider',
    'ai.registerMessageAction'],
  // Receives the prompts, rules and attachments of runs the writer starts with it.
  'ai:provider': ['ai.registerProvider'],
  // Receives microphone audio only during an explicit dictation session while selected.
  'voice:provider': ['voice.registerProvider'],
  'ui:css': ['ui.injectCSS'],
  'ui:chrome': ['ui.registerMastheadButton', 'ui.registerPanel', 'ui.registerDocumentView', 'ui.registerSelectionAction',
    'ui.registerExportFormat', 'ui.registerStatusItem', 'ui.registerActivityIndicator', 'ui.registerCreditBalance', 'ui.registerContextMenuItem', 'ui.registerSidebarBadge',
    'ui.openModal', 'ui.confirm', 'ui.showQuickPick', 'ui.notify', 'commands.registerSlashCommand',
    'commands.registerCommand', 'editor.registerFileFormatEditor', 'editor.registerBlockRenderer',
    // What a plugin draws in the page: live blocks, hover cards, margin marks, folds and inline widgets.
    'editor.registerBlockProcessor', 'editor.registerHoverProvider', 'editor.registerGutterProvider',
    'editor.registerFoldProvider', 'editor.registerInlineWidget', 'io.registerImporter', 'io.registerPublisher',
    'search.registerProvider',
    // Tabs and pages sit beside Docs, Slides and Sheets, never in place of them.
    'ui.registerWorkspaceTab', 'ui.registerPage', 'ui.activateTab', 'ui.registerSettingsTab'],
  database: ['db.query', 'db.exec', 'db.transaction', 'db.migrate', 'db.info', 'db.close'],
  'runtime:go': ['runtime.runGo'],
  'runtime:python': ['runtime.runPython'],
  'runtime:r': ['runtime.runR'],
  storage: ['storage.get', 'storage.set', 'storage.patch', 'storage.delete', 'storage.reset',
    'settings.get', 'settings.getAll', 'settings.set', 'settings.onChange',
    'secrets.get', 'secrets.set', 'secrets.delete', 'secrets.has', 'secrets.keys',
    // Go checks "storage" again on every file call, by the plugin's session.
    'data.readText', 'data.readBytes', 'data.writeText', 'data.writeBytes', 'data.readStream', 'data.writeStream',
    'data.stat', 'data.list', 'data.mkdir', 'data.delete', 'data.rename', 'data.usage'],
  // Go checks "network" again on every request, by the plugin's session.
  // net.downloadToData needs "storage" as well.
  network: ['net.request', 'net.stream', 'net.connectWebSocket', 'net.downloadToData', 'oauth.authorize'],
}

/**
 * Methods that need no permission although they run in the background:
 * api.jobs only schedules the plugin's own functions, under the caps in
 * jobs.ts, and whatever those functions call is checked like any other call.
 */
export const UNGATED_JOB_METHODS = Object.freeze(['jobs.every', 'jobs.once', 'jobs.run'] as const)

/** `namespace.method` to the permission it needs. Methods not listed need none. */
export const METHOD_PERMISSIONS: Readonly<Record<string, PluginPermission>> = Object.freeze(Object.fromEntries(
  Object.entries(grants).flatMap(([permission, methods]) => methods.map(method => [method, permission as PluginPermission])),
))

/** Registering an ai:* hook needs ai:hooks. Other hooks need no permission. */
export function hookPermission(name: string): PluginPermission | null {
  return typeof name === 'string' && name.startsWith('ai:') ? 'ai:hooks' : null
}

export function permissionError(pluginId: string, permission: PluginPermission, what: string) {
  return new Error('Plugin ' + pluginId + ' needs the "' + permission + '" permission to use ' + what +
    '. Add it to "permissions" in edzet-plugin.json.')
}

/** The trust dialog's line for a plugin that declares "ai:provider". */
export const AI_PROVIDER_TRUST = 'Acts as an AI provider. Receives your chat and inline prompts, the open folder’s rules, '
  + 'attachments you send, and can use Edzet’s tools only inside runs you start.'

/** The trust dialog's line for a plugin that declares "voice:provider". */
export const VOICE_PROVIDER_TRUST =
  'Acts as a voice input provider. Receives microphone audio only while you are actively dictating with it selected.'

/** Shared by the trust dialog and Plugins Studio's permission badges. */
export const DATABASE_RUNTIME_TRUST = {
  database: 'Use this plugin’s isolated SQLite databases. Edzet’s core database stays private.',
  'runtime:go': 'Run Go scripts and tools in Edzet’s built-in sandboxed interpreter.',
  'runtime:python': 'Run Python scripts in an isolated runtime managed by Edzet.',
  'runtime:r': 'Run R scripts in an isolated runtime managed by Edzet.',
} as const

export const RUNTIME_PERMISSIONS = ['runtime:go', 'runtime:python', 'runtime:r'] as const
