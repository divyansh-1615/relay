# Contributing to Relay

Thank you for helping improve **Relay**!

## Development Setup

### Companion (`relayd` — Go 1.24+)
```bash
cd companion
go test -v ./...
go build -o ../dist/relayd ./cmd/relay-companion
```

### Extension (Chrome & Edge MV3 — Node 20+)
```bash
cd extension
npm ci
npm run build
```

## High-Impact Areas for Contributions
- **Gemini DOM Adapter (`extension/src/content.ts`):** Updating selectors or adding support for new Gemini UI elements (e.g., Canvas panels).
- **State Compiler (`companion/internal/compiler/compiler.go`):** Improving deterministic decision, constraint, and contradiction extraction with table-driven tests.
- **Extension Tests:** Adding Vitest/Playwright tests for `content.ts` and `background.ts`.

## Pull Request Guidelines
1. Run `go test ./...` and `npm run build` before opening a PR.
2. Never log conversation content or secrets in `logging`.
3. Keep MCP tools strictly scoped (no arbitrary shell, SQL, filesystem, or HTTP execution).
