# Edzet

Edzet (`edzet.com`) is an open, AI-first desktop studio for creating documents, presentations and spreadsheets, built first for Dhivehi (Thaana) with full English support and the ability to write in other languages. Desktop builds are available for macOS (Apple Silicon), Windows (x64 and ARM64) and Linux (x64 and ARM64).

The writing, slides, spreadsheets, organisation, media, plugin and export tools all run locally on the user's computer and work offline. AI features require an internet connection and connect directly to cloud models through command-line tools the user already has installed, or through an optional OpenRouter API key.

## Bilingual writing and typography

Dhivehi and English frequently appear in the same document, and sometimes in the same paragraph. Edzet assigns direction per paragraph automatically: Thaana flows right to left and English flows left to right without manual switching. Typing, input method composition, selection, clipboard behaviour and punctuation follow native desktop conventions.

No fonts are bundled with the application. Settings provide searchable pickers for the user's installed system fonts—separately for Dhivehi, English and the interface—along with font size and line height, falling back cleanly to system defaults when set to Automatic.

The desktop interface stays focused on the page: a single compact top bar, English left-to-right chrome, and a canvas that adapts naturally to the script being written.

## Docs, Slides and Sheets in one workspace

Docs, Slides and Sheets share one desktop window. Edzet opens directly into the last item used in each folder, or a clean blank canvas when starting fresh.

- **Docs**: Markdown-based writing with full-text search, document duplication, reusable templates, revision snapshots and optional HTML Design for publication-grade layouts.
- **Slides**: Layouts, themes, transitions, speaker notes, slide show playback and native PowerPoint (`.pptx`) export.
- **Sheets**: Multiple worksheets, right-to-left sheet support, formulas, number and currency formatting (including MVR and USD), conditional formatting, data validation, bar/line/pie charts, and CSV, TSV and XLSX import and export.

In everyday work, one local folder can hold related files together—for example, a web-researched report with numbered citations, a bilingual worksheet and companion slide deck with generated illustrations, a sales register with GST calculations and monthly summaries, an official Dhivehi letter styled for A4 print, or a handbook alongside a shift schedule.

## Local files the user owns

Documents, decks and workbooks are stored as plain-text `.edzet` files (Markdown and YAML) inside folders the user chooses, organised one level deep inside an open vault. Nothing is locked inside a proprietary cloud format; files remain readable on disk in any editor. Images and other media live in a managed `assets/` folder that tracks where each file is referenced and flags unused files.

Documents export to PDF, DOCX, HTML and Markdown, and print directly from the app. The bundled HTML Design plugin adds a publication stylesheet, an HTML preview and designed PDF export. Designs stay saved with the document and can be toggled off without losing work.

## Bring-your-own AI without markup

Edzet does not resell tokens, charge per-seat AI fees or route prompts through an Edzet backend. Users connect their own existing subscriptions or API keys:

- **Claude Code** via the user's installed `claude` login
- **Codex** via the user's installed `codex` login
- **Antigravity** via the user's installed `agy` / Google sign-in
- **OpenRouter** directly via the user's own pay-as-you-go API key

AI runs support web research and image generation through the connected providers. Edzet's model picker is designed around writers: it highlights models strong at Dhivehi, surfaces smart picks (Best Dhivehi, Cheapest good and Most quota left), displays each provider's remaining quota and reset time where reported, shows thinking-level controls only for models that offer them, and supports fast keyboard navigation and shortcuts.

## Live chat and reviewed inline editing

Chat sits in a full-height sidebar alongside the workspace, scoped to the active folder so new files land where the user is working. As a model runs, chat displays live thinking and named tool calls with sensitive fields redacted. Paragraphs the AI reads or updates glow subtly in the page—with distinct styling for reads and writes—and chat runs that modify an open document lock human edits until finished or stopped.

For targeted edits inside a document, pressing `Cmd/Ctrl+K`, typing `/` on an empty line, or clicking a block's margin mark opens a compact inline action slip directly under the text. It supports drafting, rewriting and polishing, translation, grammar and flow checks, continuing, inserting, HTML design (when enabled), image generation and free instructions, plus repeating the last action with Again. Inline runs keep Edzet's side read-only until confirmation and present changes as a per-change diff or editable preview where every edit can be kept or reverted individually. Failed runs preserve the instruction and offer Retry or switching models.

## Agent Skills, plugins and MCP

Writing craft and domain guidance ship as Agent Skills. The bundled set covers Dhivehi and Thaana conventions, official and creative Dhivehi registers—`އެންމެ މާތް` (highest), `މާތް` (formal), `އާދައިގެ` (ordinary) and literary—HTML design, writing assistance, workspace organisation and plugin building. Users can add personal or vault skills and choose per chat between Manual mode (only selected skills load) and Auto mode.

An extensible plugin system lets users install plugins and Agent Skills from GitHub or a local folder, or generate new ones with AI inside Plugins Studio. Plugins can add editor, export and interface hooks, custom document views and AI tools, with declared permissions reviewed before enabling. Edzet also exposes its workspace tools to external clients over the Model Context Protocol (`edzet mcp`).

## Privacy, transparency and licence

Documents, media and settings stay on the user's machine. Edzet holds no user accounts, runs no cloud servers of its own, never sees CLI logins and collects no telemetry. The app only contacts the network to check official GitHub releases for updates, install plugins from GitHub, or call OpenRouter when a key is configured. When AI features are used, content is sent directly from the user's machine to the AI provider they chose under that provider's terms; connected coding CLIs keep their own local settings and permissions and should be used with material the user trusts.

Updates come only from official GitHub releases, are verified against published SHA-256 digests and are installed only when the user asks.

Edzet is free and open source under the GNU Affero General Public License v3.0 (AGPL-3.0). It is currently alpha software—features continue to evolve, and keeping backups of important work is recommended.
