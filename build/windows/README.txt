Fusedocs for Windows
====================

Run Fusedocs.exe. No installer is needed.

Requirements
- Windows 10 or 11 (x64 or ARM64 build to match your PC).
- Microsoft Edge WebView2 Runtime. It ships with Windows 11 and current
  Windows 10. If Fusedocs opens a blank window, install the Evergreen
  runtime from https://developer.microsoft.com/microsoft-edge/webview2/

Where Fusedocs keeps data
- Workspace database and settings: %APPDATA%\Fusedocs
- Documents vault: %USERPROFILE%\Documents\Fusedocs

Optional tools
- PDF export uses the installed Microsoft Edge or Google Chrome in headless
  mode. Set FUSEDOCS_PDF_BROWSER to a browser .exe path to choose one.
- .doc and .rtf import uses LibreOffice when it is installed.
- PDF import uses pdftotext from Poppler for Windows when it is installed.
- AI features use the Codex, Claude Code or Antigravity command-line tools
  you have installed and signed in to.

Headless MCP server for external clients:
  Fusedocs.exe mcp

The executable is unsigned. SmartScreen may ask you to confirm the first run.
