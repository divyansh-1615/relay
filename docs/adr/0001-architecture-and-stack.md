# ADR-0001: Production Stack and Architecture

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

Relay is a local-first continuity layer between Gemini web (`gemini.google.com`) and Antigravity.
Requirements:
1. Self-contained local companion requiring zero user-installed runtimes (no Python, Node, or SQLite CLI).
2. Manifest V3 Chrome extension with TypeScript, strict CSP, minimal permissions, and Native Messaging.
3. Persistent SQLite database with WAL, foreign keys, FTS5 lexical search, schema migrations, and encryption at rest for conversation content.
4. Antigravity MCP integration using the installed Antigravity configuration path (`~/.gemini/config/mcp_config.json` on Linux).
5. Canonical UI (`ui/relay-ui.html`) served locally with per-install pairing token, Host/Origin validation, and no wildcard CORS.

## Decision

1. **Local Companion (`companion/`):** Go 1.27 with `modernc.org/sqlite` (pure Go SQLite with FTS5, WAL, and busy_timeout) compiled to a single static/self-contained binary `relay-companion`.
   - Subcommands:
     - `serve`: Local HTTP UI + API server bound to `127.0.0.1` with per-install pairing token, Host/Origin validation, CSRF protection, and security headers.
     - `native-host`: Chrome Native Messaging stdio host (4-byte little-endian length-prefixed JSON).
     - `mcp`: Model Context Protocol (MCP) JSON-RPC 2.0 stdio server for Antigravity.
     - `install` / `uninstall` / `repair` / `doctor` / `status`: Guided setup, atomic config backup/restoration, and health checks.
2. **Encryption at Rest:** AES-256-GCM envelope encryption of sensitive conversation messages, artifact bodies, and handoff payloads stored in SQLite, with the 256-bit Data Encryption Key (DEK) stored in the OS credential store (`secret-tool` / libsecret on Linux, Keychain on macOS, Credential Manager on Windows) or an owner-only (`0600`) keyfile in the OS app-data directory when a headless environment has no secret-service daemon.
3. **Browser Extension (`extension/`):** TypeScript compiled with `esbuild` to Manifest V3 (`dist/`), with `content.ts`, `background.ts`, `sidepanel.ts`, and `sidepanel.html`.
4. **Canonical UI (`ui/`):** Unmodified `ui/relay-ui.html` preserved as golden reference. Production UI (`companion/internal/ui/assets/index.html` + `adapter.js`) embeds the exact visual system without the demo dataset or preview badge.

## Consequences

- Zero runtime dependencies for end users.
- Single binary handles Native Messaging, MCP stdio, HTTP UI, migrations, and installer/repair flows.
- Cross-process database access is coordinated via SQLite WAL + `busy_timeout(5000)` + transactional writes.
