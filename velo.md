# Edzet

Edzet is a desktop document studio for macOS, built around Markdown and designed first for Dhivehi (Thaana) writing, with full support for English. It runs offline, stores everything as plain files in folders the user owns, and connects to AI through command-line tools the user already has installed.

## Writing in two scripts

Dhivehi and English often share a single document, sometimes a single paragraph. Edzet lets each paragraph take its own direction: Thaana flows right to left and English flows left to right, each in its natural order, with no manual switching. Typing, input method composition, selection, clipboard handling and punctuation behave the way they do in any native text editor.

Fonts come from the user's own system. Settings offer searchable pickers for a Dhivehi font, an English font and the interface font, along with font size and line height. Choosing Automatic falls back cleanly to system defaults. Nothing is bundled with the application.

The canvas is the centre of the screen. The top bar is a single compact row, and the interface chrome stays in English and left to right, while document content adapts to whatever script it contains.

## One studio for documents, slides and sheets

Docs, Slides and Sheets live in one window. The app opens straight into the last item used in each folder, or into a plain blank canvas when there is nothing to reopen. Slides support layouts, themes, speaker notes, a slide show and PowerPoint export. Sheets support multiple worksheets, formulas, number formats, conditional formatting, data validation, charts, and CSV, TSV and XLSX import and export.

## Files the user keeps

Documents are saved as `.edzet` files: Markdown with a short YAML header, readable in any text editor. Folders are organised one level deep inside an open vault, and the app never hides the files it creates. Full-text search covers titles and bodies. Documents can be duplicated, and reusable templates can be created, saved from a document, edited, deleted and applied. Revision snapshots let the user return to earlier versions. Images and other media sit in a managed assets folder, which shows where each file is used and flags files nothing references.

## Export and publication

Documents export to PDF, DOCX, HTML and Markdown, and print directly from the app. An optional HTML Design feature adds a publication stylesheet, an HTML view and a designed PDF export, so a document can be laid out as a finished page. The design is stored with the document and can be switched off without losing it.

## AI without lock-in

Edzet works with Codex, Claude Code and Antigravity through the command-line tools already signed in on the user's machine, and with OpenRouter through the user's own API key. Edzet does not hold accounts or pass data through its own servers. Model choice is per tool and remembered on the machine.

The model picker is built around writing. It shows the models that handle Dhivehi well, a cheapest good option and the provider with the most quota remaining, along with each provider's quota percentage and reset time where the provider reports it. Thinking level appears only for models that offer it. Keyboard shortcuts cover every choice.

Chat shows live thinking and tool activity as the model works, with each call named and its arguments redacted. Each chat turn states the active folder and its working directory, so the model always works in the place the user is looking at.

## Inline editing with review

Pressing Cmd/Ctrl+K, or typing `/` on an empty line, opens a compact action slip inside the page. It offers drafting, rewriting and polishing, translation, grammar and flow checks, continuing, inserting, HTML design and image generation. The slip can take a free instruction, and Again repeats the last action.

While the model works, the paragraphs it touches glow softly. Reads and writes look different, and the document is locked against human edits during a run that changes it. Results appear as a diff. Each change can be kept or reverted on its own, and nothing is applied until the user confirms. Retry and a different model are offered when a run fails.

## Agent Skills and plugins

Writing guidance ships as Agent Skills. The bundled set covers Dhivehi and Thaana conventions, the writing registers `އެންމެ މާތް` (highest), `މާތް` (formal), `އާދައިގެ` (ordinary) and literary, along with plugin building, workspace organisation, writing assistance and HTML design. Users add their own skills in a personal folder or a vault folder. Each chat chooses its skills. In Manual mode only the chosen skills apply, and in Auto mode the model may read the skills it has been given.

Plugins 2.0 extend the studio with editor, export and interface hooks, custom document views and plugin-provided tools. Each plugin declares its permissions and is reviewed before it is enabled. Edzet's own tools are also available to external clients over the Model Context Protocol.

## Privacy and ownership

Edzet works without an internet connection. Documents, media and settings stay on the user's machine, in folders the user chooses. Updates come only from official GitHub releases, are checked against published digests and are installed only when the user asks. The software is free and licensed under the GNU Affero General Public License v3.0.

Edzet is alpha software. Features are still changing, and backups of important work are recommended.
