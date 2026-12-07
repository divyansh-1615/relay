# Relay

Relay is a local-first continuity layer between Gemini web (`gemini.google.com`) and Antigravity.

## Components

- `companion/`: Self-contained Go binary (`relay-companion`) providing SQLite WAL storage with AES-256-GCM encryption at rest, deterministic handoff compilation, BM25 lexical retrieval, Chrome Native Messaging host, MCP stdio server, loopback UI server, and guided installer/repair/uninstall.
- `extension/`: Chrome Manifest V3 extension (TypeScript + esbuild) for explicit Gemini web conversation capture and side-panel workflow.
- `ui/relay-ui.html`: Unmodified golden visual reference (`SHA-256: bdd7fb6edaa8587573ff41202be2ccf63a0e095eb9b7925479a3d532fab08ef6`).

## Installation & Run

```bash
# Build release package
bash scripts/package-release.sh

# Install Native Messaging host & Antigravity MCP registration (with automatic backup)
./dist/relay-companion install --extension-id <your-chrome-extension-id>

# Start local UI & API companion (loopback only)
./dist/relay-companion serve

# Check real connection health
./dist/relay-companion status
```

## Antigravity Usage

Once installed, Antigravity discovers the `relay` MCP server from `~/.gemini/config/mcp_config.json` with 8 tools:
- `relay_list_handoffs`
- `relay_get_context`
- `relay_search_evidence`
- `relay_get_artifact`
- `relay_acknowledge_revision`
- `relay_report_progress`
- `relay_check_updates`
- `relay_get_source_passages`

## Uninstall

```bash
# Preserve local Relay data while restoring Antigravity config
./dist/relay-companion uninstall

# Or permanently delete all Relay data
./dist/relay-companion uninstall --delete-data
```
