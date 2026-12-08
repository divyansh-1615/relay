#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_DIR="${HOME}/.local/bin"
EXT_ID="${1:-}"

mkdir -p "$BIN_DIR"

if [[ -x "$ROOT/dist/relayd" ]]; then
  cp "$ROOT/dist/relayd" "$BIN_DIR/relayd"
elif [[ -x "$ROOT/relayd" ]]; then
  cp "$ROOT/relayd" "$BIN_DIR/relayd"
elif command -v go >/dev/null 2>&1 && [[ -d "$ROOT/companion" ]]; then
  echo "==> Building relayd from source..."
  (cd "$ROOT/companion" && go build -trimpath -ldflags="-s -w" -o "$BIN_DIR/relayd" ./cmd/relay-companion)
else
  echo "error: no prebuilt relayd binary found and Go is not installed." >&2
  exit 1
fi

chmod 755 "$BIN_DIR/relayd"
ln -sf "$BIN_DIR/relayd" "$BIN_DIR/relay-companion"

if [[ -d "$ROOT/extension" && ! -d "$ROOT/extension/dist" ]] && command -v npm >/dev/null 2>&1; then
  echo "==> Building Chrome/Edge extension..."
  (cd "$ROOT/extension" && npm install --no-audit --no-fund && npm run build)
fi

echo "==> Installing Relay Autopilot daemon, Native Messaging hosts, and Antigravity MCP/plugin..."
if [[ -n "$EXT_ID" ]]; then
  "$BIN_DIR/relayd" install --extension-id "$EXT_ID"
else
  "$BIN_DIR/relayd" install
fi

EXT_PATH="$ROOT/extension/dist"
if [[ ! -d "$EXT_PATH" && -d "$ROOT/extension" ]]; then
  EXT_PATH="$ROOT/extension"
fi

cat <<EOF

Relay Autopilot installed!
  Binary:  $BIN_DIR/relayd
  Status:  $("$BIN_DIR/relayd" status | grep -o '"version": "[^"]*"' || echo "v2.0.0")

Next (one-time browser pairing, 100% free):
  1. Open chrome://extensions (or edge://extensions) and enable Developer mode.
  2. Click "Load unpacked" and select:
       $EXT_PATH
  3. Copy the Extension ID shown on the card and run:
       $BIN_DIR/relayd install --extension-id <EXTENSION_ID>

After that, just chat on https://gemini.google.com and open Antigravity — no buttons needed.
EOF
