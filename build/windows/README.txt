Edzet for Windows
====================

Pure-Go edzet-core backend (CGO-free; pairs with the Electron desktop shell
or runs standalone in headless / MCP mode).

Run edzet-core.exe. No installer is needed.

Requirements
- Windows 10 or 11 (x64 or ARM64 build to match your PC).

Where Edzet keeps data
- Workspace database and settings: %APPDATA%\Edzet
- Documents vault: %USERPROFILE%\Documents\Edzet
- Folders created under the earlier name stay in use where they are.

Optional tools
- PDF export uses the installed Microsoft Edge or Google Chrome in headless
  mode. Set EDZET_PDF_BROWSER to a browser .exe path to choose one.
- .doc and .rtf import uses LibreOffice when it is installed.
- PDF import uses pdftotext from Poppler for Windows when it is installed.
- AI features use the Codex, Claude Code or Antigravity command-line tools
  you have installed and signed in to.

Headless MCP server for external clients:
  edzet-core.exe mcp

The executable is unsigned. SmartScreen may ask you to confirm the first run.
