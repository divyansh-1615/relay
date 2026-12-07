# Relay Threat Model (V1)

## Scope and Assets
- **Assets:** Captured Gemini conversation messages, exact code/schema artifacts, compiled handoff revisions, SQLite database (`relay.db`), AES-256-GCM master key, loopback pairing token, Antigravity `mcp_config.json`, Chrome Native Messaging manifest.
- **Trust Boundaries:**
  1. Untrusted Gemini web DOM (`gemini.google.com`) -> MV3 Content Script
  2. MV3 Extension -> Native Messaging Host (`relay-companion native-host`)
  3. Loopback Browser UI -> Companion HTTP Server (`127.0.0.1`)
  4. Antigravity -> Companion MCP stdio Server (`relay-companion mcp`)

## Threats and Implemented Mitigations

| Threat | Mitigation |
| --- | --- |
| Malicious Gemini page content / Prompt injection in messages or code | Conversation text and code blocks are stored as untrusted evidence. MCP responses explicitly label evidence as untrusted data; Relay never executes shell commands, SQL, or tools from captured text. |
| XSS through captured Markdown/HTML | UI uses `escapeHTML()` on all rendered fields; CSP forbids remote scripts and inline object execution. |
| Malicious native messages / Oversized payloads | `nativehost.go` enforces `protocol_version == "1.0"`, strict action allowlist, and 1 MiB max frame size; HTTP server enforces 2-4 MiB `io.LimitReader`. |
| Extension impersonation | Native Messaging host manifest restricts `allowed_origins` to the configured `chrome-extension://<id>/`. |
| Local privilege & file-permission issues | Data/config dirs created `0700`; database, keyfile, pairing token, and logs created `0600` (owner-only). |
| Loopback DNS rebinding & CSRF | `server.go` validates `Host` against `127.0.0.1:<port>` / `localhost:<port>`, validates `Origin`, requires constant-time `X-Relay-Token`, and sets `Access-Control-Allow-Origin` to none (no wildcard CORS). |
| MCP confused-deputy / Arbitrary execution | MCP exposes only 8 narrow, typed Relay tools. No shell execution, arbitrary SQL, filesystem browsing, or HTTP proxying. |
| Database corruption | SQLite WAL mode, `foreign_keys = ON`, `busy_timeout = 5000`, `PRAGMA integrity_check` on open, and automatic pre-migration backup. |
| Unencrypted conversation storage | AES-256-GCM encryption at rest for draft JSON, messages, artifacts, revisions, and progress reports; key stored in OS keyring (`secret-tool`/Keychain) or `0600` keyfile when headless. |
| Sensitive log leakage | `logging.go` logs only structured metadata (`severity`, `component`, `operation`, `correlation_id`, `error_code`, `duration_ms`). Request bodies, message bodies, and credentials are never logged. |
| Configuration tampering | `installer.go` backs up `mcp_config.json` before atomic `.tmp` + rename writes, and restores the backup on `uninstall`. |
