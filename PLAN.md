# FuseDocs implementation plan

## Scope and baseline

FuseDocs is a local desktop writing studio for Dhivehi letters, stories, essays, articles and notes. The writing workspace and exports work offline. AI is optional and uses installed, authenticated Codex, Claude Code and Antigravity CLIs. Phase 0 establishes the repository and implementation contracts. Wave 1 is the first runnable build.

Use Go 1.26.2, Wails v3.1.0, modernc.org/sqlite v1.63.0, MCP Go SDK v1.8.0, Svelte 5.59.2, Vite 7.3.8, Svelte Vite plugin 6.2.4, TypeScript 5.9.3, svelte-check 4.7.8 and @wailsio/runtime 3.1.0 as initial pins. The development machine reports Darwin arm64, macOS 27.2.1, Go 1.26.2, Node 26.0.0 and npm 11.12.1. Vite and Svelte versions were checked in Spinoff's installed dependencies. Use macOS 15.0 as the initial deployment target, matching Spinoff's build configuration. Treat support on an actual macOS 15 host as a separate verification claim.

Spinoff's source patterns are useful for Wails asset embedding and service registration, reproducible binding generation, one SQLite connection, authenticated Streamable HTTP and stdio, per-CLI model discovery and stream parsing, and temporary app staging with rollback. Its modal, sidebar chat and activity components are design references. Inspect only relevant source and manifests. Use fresh FuseDocs runtime state and credentials.

## Repository layout

```text
<checkout>/
  AGENTS.md
  GEMINI.md
  PLAN.md
  Makefile
  go.mod
  go.sum
  build/
    bin/                            # generated Wails CLI and Go executable
    macos/{Info.plist,package.sh}
  cmd/fusedocs/{main.go,desktop_darwin.go,desktop_other.go}
  internal/
    model/{workspace.go,writing.go,settings.go,errors.go}
    store/{store.go,workspace.go,writing.go,settings.go,migrations/001_initial.sql}
    app/{workspace.go,documents.go,library.go,settings.go,exports.go,events.go,ai.go,owner.go}
    export/{export.go,document.go,html.go,markdown.go,docx.go,pdf_darwin.go,pdf_other.go}
    desktop/{workspace.go,writing.go,library.go,exports.go,ai.go}
    mcp/{server.go,tools.go,loopback.go,stdio.go,activity.go,owner_client.go}
    ai/{runner.go,models.go,codex.go,claude.go,antigravity.go,events.go,redact.go,prompts.go}
  frontend/
    assets.go                       # embed the production dist directory
    dist/                           # generated Vite assets
    package.json
    package-lock.json
    index.html
    tsconfig.json
    vite.config.ts
    bindings/                       # generated from the Go services
    src/
      main.ts
      App.svelte
      app.css
      lib/
        api/{workspace.ts,writing.ts,ai.ts,exports.ts}
        stores/{workspace.svelte.ts,editor.svelte.ts,settings.svelte.ts,chat.svelte.ts}
        components/{Masthead,DocumentTree,Modal,Status}.svelte
        editor/{ThaanaEditor,LetterView,StoryView,EssayView,NoteView}.svelte
        editor/{phonetic.ts,selection.ts}
        modals/{Typography,Settings,Setup,Templates,Style,Glossary,References,Export,Revision}.svelte
        ai/{SidebarChat,ModelPicker,Thinking,MCPActivity,MarkdownMessage,InlineReview}.svelte
        ai/{context.ts,diff.ts,chatStorage.ts}
  release/FuseDocs.app                  # verified local artifact
```

Keep domain types in `model`, SQL and migrations in `store`, authorization-independent application invariants in `app`, transport adapters in `desktop` and `mcp`, renderers in `export`, and process management in `ai`. Avoid imports from the core into desktop or MCP. Start Wails with `application.New`, generated services and the production asset handler. Dispatch the `mcp` subcommand before desktop initialization. Compile a headless command path for non-macOS Go tests.

Pin the Wails CLI in Make. Generate TypeScript bindings from the same Go version used to compile. Generate Vite assets before the production build and provide an embeddable placeholder for clean-tree Go test and binding generation. Build with CGO enabled for macOS arm64. Stage the app under `release/`, install executable, Info.plist and any licensed resource notices, lint the plist, ad-hoc sign and strictly verify before moving into place. Restore the prior bundle if publication fails. Verify the installed bundle and launch its own executable during acceptance.

## SQLite

Default workspace data location is `~/Library/Application Support/FuseDocs/`, with a `FUSEDOCS_DATA_DIR` override. Store `workspace.sqlite` there with owner-only access, outside the bundle and checkout. The default vault is `~/Documents/FuseDocs`, with a `FUSEDOCS_VAULT_DIR` override. It stores portable `.fuse` files. Use one connection per workspace owner, `journal_mode=WAL`, `foreign_keys=ON` and a bounded busy timeout. Apply versioned migrations transactionally and check the version at open. All IDs below are application-generated UUID strings. JSON columns are UTF-8 TEXT checked with `json_valid`. Timestamps are UTC RFC 3339 strings. Fields are required unless marked nullable.

| Table | Columns and constraints |
| --- | --- |
| `projects` | `id PK, name, default_style_id FK nullable, version, created_at, updated_at, deleted_at nullable`. Default profile must be shared or belong to the project. |
| `folders` | `id PK, project_id FK, parent_id FK nullable, name, position, version, created_at, updated_at, deleted_at nullable`. Parent belongs to the same project. Moves reject cycles. |
| `documents` | `id PK, project_id FK, folder_id FK nullable, kind CHECK(letter,story,essay,article,note), title, body, style_id FK nullable, position, version, created_at, updated_at, deleted_at nullable`. Folder and optional style validated against project. |
| `letter_metadata` | `document_id PK/FK, variant CHECK(official,personal), sender, recipient, letter_date, subject, closing`. Document body lives in `documents.body`. Letter date is an ISO date or empty during drafting. |
| `story_outlines` | `document_id PK/FK, plot, outline`. Plot and outline are editable text. |
| `sections` | `id PK, document_id FK, kind CHECK(chapter,section), title, body, position, created_at, updated_at, deleted_at nullable`. Initial sectioned view is stories. |
| `style_profiles` | `id PK, project_id FK nullable, name, register CHECK(highest,formal,ordinary,literary), instructions, version, created_at, updated_at, deleted_at nullable`. Null project means shared. |
| `glossary_entries` | `id PK, project_id FK nullable, term, preferred_spelling, definition, example, version, created_at, updated_at, deleted_at nullable`. Shared and project-local entries supported. |
| `reference_notes` | `id PK, project_id FK nullable, title, source_label, excerpt, version, created_at, updated_at, deleted_at nullable`. |
| `templates` | `id PK, project_id FK nullable, name, kind, content_json, version, created_at, updated_at, deleted_at nullable`. Content uses the document snapshot contract. Seed the built-in document types using stable IDs. Preserve user edits across upgrades. |
| `revisions` | `id PK, document_id FK, version, label, source CHECK(user,ai,mcp,restore), snapshot_json, created_at`. Immutable ordered history. Multiple named snapshots can capture the same version. |
| `settings` | `key PK, value_json, version, updated_at`. Explicit non-secret key allowlist with type and range validation. |

Index project/parent/position for folders, project/folder/position for documents, document/position for sections, document/created_at for revisions and project/name or project/term for library items. Resolve sort ties by ID. Enforce type-specific rows and same-project references in transactional domain commands. Use optimistic versions on editable rows. Document aggregate mutations, including metadata, outlines and sections, use and advance the document version. Reordering validates the entire supplied sibling list and updates it in one transaction.

Use logical deletion and keep revision history. Deleting a parent hides descendants through ancestor visibility, with no orphaned child rows. Project or document moves and deletion return affected IDs. A revision captures title, body, type-specific data, ordered sections and style assignment. Restore checks the current version and writes a new revision in the same transaction. Autosave debounces and serializes writes per document. On conflict, retain the user's draft and offer reload or review against the current saved version. Publish one `workspace:changed` event per committed mutation or transaction with operation, project IDs, document IDs, affected entity IDs and applicable versions. Carry no text or tokens in these events.

## Desktop bindings and exports

Register the following Wails services in `internal/desktop` using `application.NewService`. Bind typed inputs and result DTOs. Use stable error codes for validation, not found, version conflict, authorization, busy and unavailable. The Go domain owns authoritative defaults, permissions and validation.

| Service | Binding methods |
| --- | --- |
| WorkspaceService | `GetWorkspace, ListProjects, GetProject, CreateProject, UpdateProject, DeleteProject, ListFolders, GetFolder, CreateFolder, UpdateFolder, MoveFolder, ReorderFolders, DeleteFolder, GetSettings, UpdateSettings, Batch` |
| WritingService | `ListDocuments, GetDocument, CreateDocument, UpdateDocument, MoveDocument, ReorderDocuments, DeleteDocument, GetLetter, UpdateLetter, GetOutline, UpdateOutline, ListSections, GetSection, CreateSection, UpdateSection, MoveSection, DeleteSection, ReorderSections, ListRevisions, GetRevision, CreateSnapshot, RestoreRevision` |
| LibraryService | `ListTemplates, GetTemplate, CreateTemplate, UpdateTemplate, DeleteTemplate, ApplyTemplate, ListStyles, GetStyle, CreateStyle, UpdateStyle, DeleteStyle, ListGlossary, GetGlossaryEntry, CreateGlossaryEntry, UpdateGlossaryEntry, DeleteGlossaryEntry, ListReferences, GetReference, CreateReference, UpdateReference, DeleteReference` |
| ExportService | `ExportDocument, PrintDocument`. Native dialog grants the desktop-selected destination. |
| AIService | `ListHarnesses, ListModels, StartChat, StartInlineAction, CancelRun, GetRun, ApplyInlineAction`. Start methods return a run ID. `GetRun` reconciles missed events. |

Export from a consistent saved document snapshot. Build a shared document representation with language, heading hierarchy, paragraphs and directional metadata. Escape HTML and insert `lang="dv"`, `dir="rtl"` or `dir="auto"` as applicable. Markdown uses UTF-8 text and supports RTL-aware rendering in compatible readers. DOCX uses OOXML paragraph bidi and run RTL properties, consistent font declarations and XML escaping. Use a local macOS WebKit print rendering path for shaped, paginated PDF and native print from the same escaped HTML. Verify selectable Thaana and mixed-direction layout with real exports. Keep print dialogs in the desktop only. Stdio and HTTP exports return bounded inline content or a relative artifact in a FuseDocs-owned export directory. Reject traversal, symlinks and overwrite attempts outside that contract.

## MCP transport and tools

Use one server registration for desktop Streamable HTTP and standalone stdio. Bind TCP4 on `127.0.0.1:0` and protect `/mcp` with a 32-byte random desktop-session bearer. Compare credentials in constant time, validate Host/Origin, avoid browser CORS grants, and bound body size and request lifetime. Shut down active requests before closing storage. Keep the desktop endpoint and token private to FuseDocs.

Use an exclusive workspace owner lease. When the desktop owns the DB, `fusedocs mcp` proxies tool requests over its authenticated loopback endpoint. Resolve that endpoint through an owner-only runtime descriptor with stale-owner detection and atomic replacement. When no owner exists, stdio can acquire the lease and open the DB directly. If standalone stdio owns it, desktop startup reports that the workspace is busy. Use stdout for MCP protocol only and stderr for redacted diagnostics. Never open a second connection to the desktop workspace through stdio. Test races between desktop startup and standalone stdio.

All tool names begin with `fusedocs_`. The following are exact suffixes. Use typed schemas, bounded list pagination, and explicit expected versions on mutation inputs. Create and list results return stable IDs. Update inputs omit unchanged fields and distinguish explicit clears from absent values. Publish mutation events after commit, including proxied stdio mutations. Keep external writes and sidebar writes subject to the same domain validation.

| Resource | Tool suffixes |
| --- | --- |
| Workspace and projects | `get_workspace`, `list_projects`, `get_project`, `create_project`, `update_project`, `delete_project` |
| Folders | `list_folders`, `get_folder`, `create_folder`, `update_folder`, `move_folder`, `reorder_folders`, `delete_folder` |
| Documents | `list_documents`, `get_document`, `create_document`, `update_document`, `move_document`, `reorder_documents`, `delete_document` |
| Letter and story data | `get_letter`, `update_letter`, `get_outline`, `update_outline` |
| Sections and chapters | `list_sections`, `get_section`, `create_section`, `update_section`, `move_section`, `reorder_sections`, `delete_section` |
| Templates | `list_templates`, `get_template`, `create_template`, `update_template`, `delete_template`, `apply_template` |
| Styles and registers | `list_styles`, `get_style`, `create_style`, `update_style`, `delete_style` |
| Glossary | `list_glossary`, `get_glossary_entry`, `create_glossary_entry`, `update_glossary_entry`, `delete_glossary_entry` |
| References | `list_references`, `get_reference`, `create_reference`, `update_reference`, `delete_reference` |
| History | `list_revisions`, `get_revision`, `create_snapshot`, `restore_revision` |
| Export, settings and batch | `export_document`, `get_settings`, `update_settings`, `batch` |
| Plugins | `list_plugins`, `enable_plugin`, `disable_plugin` |

Batch is a bounded ordered list of typed domain commands executed atomically, for example creating documents from a template or moving and reordering selected documents. Exclude nested batches, subprocesses and filesystem effects. Return indexed validation errors and roll back all writes on failure. Tool catalog parity tests compare registered schemas and results across desktop HTTP and stdio.

## AI runtime and frontend

Start each CLI through an argument array using its installed binary and native login. Give the model only scoped FuseDocs MCP workspace access. For Codex, set `default_tools_approval_mode="approve"` on `mcp_servers.fusedocs` with the token in a dedicated child environment variable, read-only sandboxing and shell tool disabled. For Claude Code, use strict isolated MCP configuration and the FuseDocs tool allowlist. For Antigravity, use ACP over stdio with native Google sign-in, a FuseDocs-owned profile and HTTP `mcpServers`. Leave ACP filesystem and terminal capabilities disabled. Allow model reads of FuseDocs spill and MCP schema files and deny model writes and shell commands. Validate installed CLI flags and behavior against real runs. Discover models per provider, keep `Default` available when discovery fails and leave model selection to the provider for that choice.

Normalize CLI streams into `ai:run` events with `runId, sequence, scope, harness, kind, status, text, callId, toolName, arguments, sessionId` as applicable. Deliver provider-exposed Thinking or activity and stream response deltas. Use server-observed MCP calls for exact `fusedocs_*` names and status, correlated to the owning run. Merge starts and completions by call ID, format bounded redacted arguments and drop duplicate AGY wrappers and empty process rows. Use a redacted bounded event buffer for reconnect and sanitize errors before display. Cancel subprocesses and their outstanding requests on explicit cancellation or workspace shutdown. Keep session identity scoped by project/document and harness. Serialize runs that share a provider session.

Use a persistent Svelte 5 app shell with a compact masthead, project/folder tree, central writing canvas and collapsible sidebar. Use `$state` and `$derived` in workspace, editor, settings and chat stores. Subscribe at app scope and reconcile mutations by ID and version. Share `Modal.svelte` for focus handling, Escape, accessible labels and focus return. Keep secondary features in the relevant modal. Use keyboard operable tree and section ordering controls.

Build `ThaanaEditor` around native text input with a Dhivehi RTL canvas and mixed-direction fields. Start with 20 px type and 1.8 line height, subject to native visual review. Provide input controls in Typography. Apply phonetic conversion to opt-in typed sequences only, with a documented mapping, undoable edits, and no conversion during IME composition or paste. LetterView shows official and personal structure. StoryView keeps plot, outline and chapters reachable while retaining the writing canvas. EssayView handles essays and articles. NoteView opens a plain canvas. Bind style, glossary and reference context in both AI modes using the current saved profile and relevant user-authored entries.

Sidebar chat owns the latest 50 messages per stable workspace/project/document storage key. Persist per-harness SessionID and model preference with a versioned JSON envelope and handle unavailable storage gracefully. Keep in-flight state in the app store so collapse or navigation leaves the run active in its original scope. Render Markdown with raw HTML disabled, sanitized links, blocked remote images and per-block automatic direction. Show exact tool names, redacted JSON and Running/Done/Failed indicators in the same chat timeline as Thinking and responses.

InlineReview supports draft, rewrite/polish, English–Dhivehi translation, grammar/spelling/flow and continuation. Capture saved document version and target body/section/selection. Inline calls get a read-only capability or no MCP mutation capability. Present live Thinking and an editable preview with an optional diff. Apply only after explicit user confirmation and a version and target check. Save a pre-apply snapshot and the accepted text in one transaction. Preserve manual edits when a later event arrives.

## Waves and ownership

The lead assigns one writer per file, freezes shared interfaces before parallel work and merges sequentially. Delegates include test evidence and the paths they changed in their handback. Each handoff repeats the credential isolation and local-only Git rules. Use disjoint path assignments even when delegates share a checkout. The lead owns generated bindings and contract changes once parallel work begins.

| Wave | Delegates and write ownership | Integrated exit criteria |
| --- | --- | --- |
| 1. Scaffold, store and package | One foundation delegate owns `go.mod`, `go.sum`, `cmd/fusedocs/`, `internal/model/`, `internal/store/`, `Makefile`, `build/macos/` and the minimal frontend boot, manifest and embedding. Lead verifies the initial binding and event decisions. | A clean checkout migrates a workspace, starts an empty desktop and produces a strictly verified Apple Silicon bundle. |
| 2. Writing workspace | Go delegate owns `internal/model/`, `internal/store/`, the non-AI files in `internal/app/` and `internal/desktop/`, and `internal/export/`. Frontend delegate owns `frontend/src/` and reads the agreed DTOs and generated bindings. Lead owns composition, build files and generated bindings. | Create and reopen each document type, edit letters and story chapters, exercise project/folder moves, history, type and style controls, and inspect real print/PDF/DOCX/Markdown/HTML exports. |
| 3. MCP and AI | Go delegate owns `internal/mcp/`, `internal/ai/`, `internal/app/{ai.go,owner.go,events.go}` and `internal/desktop/ai.go`. Frontend delegate owns `frontend/src/` including sidebar, inline review and style/glossary/reference/template modals. Lead owns command wiring, other shared Go files, dependency pins and generated bindings. | HTTP and stdio expose the same catalog, real mutations refresh the desktop, and CLI tests verify prompts, redacted activity, persistence, session resume and inline apply. |
| 4. Integration and polish | Lead owns integration and package. For parallel fixes, backend delegate owns `internal/` and its tests. Frontend delegate owns `frontend/src/` and frontend tests. Lead owns command wiring, dependencies, build and bindings. | Run packaged app end to end with native Thaana input, mixed RTL/LTR, exports, an external stdio client and all available logged-in harnesses. Record any missing login as an unverified acceptance case. |

Run the following gate after each integrated wave. Begin the next wave only after the lead reviews the diff, checks owners' results and verifies the current bundle. Wave 1 also proves the gate from a fresh checkout.

```sh
make bindings
go test ./...
npm ci --prefix frontend
npm run check --prefix frontend
npm run build --prefix frontend
make package
file release/FuseDocs.app/Contents/MacOS/fusedocs
codesign --verify --strict release/FuseDocs.app
cmp -s AGENTS.md GEMINI.md
git diff --check
```

Require Svelte Check to report zero errors and zero warnings and `file` to identify Mach-O arm64. Review the staged diff and commit locally. Keep generated build output ignored.

For asynchronous waves, the lead records delegate/task IDs, owners and the wave's exit criteria. Schedule a one-shot T3 watchdog for each check that requires waiting, with the lead thread and wave context, the verification commands and the credential isolation rule. Process normal delegate completion notifications as they arrive. When a watchdog fires while work is active, schedule the next required check. When work has settled, run the gate, report results to the lead and retire outstanding watchdogs for that wave. Keep short local checks in the active turn.

Final acceptance covers installed bundle launch and relaunch, durable WAL writes, rollback and version conflicts, authenticated vs. rejected MCP requests, stdio parity while the desktop owns the workspace, prompt context and per-harness session resume, exact redacted tool progress and error states, chat survival across navigation, inline review before apply, and readable/exported Thaana. Verify real installed CLI behavior where a FuseDocs-authorized login exists. Keep unavailable login cases explicit in the release report.
