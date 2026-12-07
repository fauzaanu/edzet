# Security policy

## Reporting a vulnerability

Please do not open a public issue for a security problem.

Report it privately through the repository's **Security** tab, with **Report a vulnerability**. Include the affected version or commit, your operating system, the steps to reproduce it and what an attacker could gain. Remove API keys, tokens and private writing first.

Edzet is maintained by one person, so replies are best effort. Please allow time for a fix before sharing details publicly.

## Supported versions

Edzet is alpha software. Only the latest code on `main` receives security fixes.

## What is in scope

- Reading or writing files outside the open vault or chosen export location
- Access to the local MCP server without its session token
- Leaks of API keys or tokens into logs, URLs, events or browser storage
- An AI run gaining shell access or direct file writes
- Documents or imported files that run code in the app

Plugins run inside the app with access to your documents by design, so a plugin you install doing so is not a vulnerability. A way to run a plugin without your consent is.
