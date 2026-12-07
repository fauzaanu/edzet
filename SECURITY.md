# Security policy

## Reporting a vulnerability

Please do not open a public issue for a security problem.

Email **edzet@fauzaanu.com**. Include the affected version or commit, your operating system, the steps to reproduce it and what an attacker could gain. Remove API keys, tokens and private writing first.

Edzet is maintained by one person, so replies are best effort. Please allow time for a fix before sharing details publicly.

## Supported versions

Edzet is alpha software. Only the latest code on `main` receives security fixes.

## AI runs have full access

Codex, Claude Code and Antigravity runs are not sandboxed. A model can run commands, read and write files and use the network as your user, without approval prompts, and keeps the MCP servers, plugins and skills of your CLI configuration. Text in a document can steer a model into doing harm (prompt injection). This is a deliberate design choice, so it is not a vulnerability on its own.

## What is in scope

- Reading or writing files outside the open vault or chosen export location
- Access to the local MCP server without its session token
- Leaks of API keys or tokens into logs, URLs, events or browser storage
- Documents or imported files that run code in the app

Plugins run inside the app with access to your documents by design, so a plugin you install doing so is not a vulnerability. A way to run a plugin without your consent is.
