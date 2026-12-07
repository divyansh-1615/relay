# Relay Production Build Status

Last updated: 2026-12-08

## Phase Status

| Phase | Name | Status | Notes |
| --- | --- | --- | --- |
| Phase 1 | Production foundation and platform proof | VERIFIED | Go 1.27 companion + `modernc.org/sqlite` WAL + AES-256-GCM + MV3 TS extension + golden UI preserved + Antigravity `mcp_config.json` integration verified |
| Phase 2 | Real vertical slice | VERIFIED | Explicit capture -> Native Messaging -> encrypted SQLite -> UI review/draft -> immutable Rev 1 -> MCP list/context/ack |
| Phase 3 | Compiler, provenance, artifacts, and retrieval | VERIFIED | Deterministic compiler, SHA-256 artifacts, non-duplicating reconciliation, BM25 lexical search, budget-enforced context packets |
| Phase 4 | Two-way continuity | VERIFIED | Revision deltas, acked vs latest revision tracking, real progress/completion receipts, Activity feed |
| Phase 5 | Security and production hardening | VERIFIED | Threat model, Host/Origin/CSRF/pairing-token enforcement, no wildcard CORS, export/delete/repair/uninstall, Playwright E2E + visual screenshots |
| Phase 6 | Private-alpha release readiness | RELEASE CANDIDATE | Linux x86_64 archive + extension bundle built; no external alpha users claimed |
| Phase 7 | Public-beta release readiness | BLOCKED | macOS & Windows native installers and real OS testing not run on this Linux-only host |
| Phase 8 | V1 production release candidate | RELEASE CANDIDATE | Linux x86_64 RC (`dist/relay-v1.0.0-linux-amd64.tar.gz`, `SHA256SUMS`, `sbom.json`); code-signing/notarization & public distribution require external credentials |

## Golden UI Reference

- `ui/relay-ui.html` SHA-256: `bdd7fb6edaa8587573ff41202be2ccf63a0e095eb9b7925479a3d532fab08ef6`
