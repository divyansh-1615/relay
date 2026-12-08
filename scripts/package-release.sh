#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST="$ROOT/dist"
STAGE="$DIST/relay-v1.0.0-linux-amd64"

rm -rf "$STAGE"
mkdir -p "$STAGE/extension"

echo "==> Building relayd / relay-companion..."
(cd "$ROOT/companion" && go build -trimpath -ldflags="-s -w" -o "$STAGE/relayd" ./cmd/relay-companion)
cp "$STAGE/relayd" "$STAGE/relay-companion"
systemctl --user stop relayd.service 2>/dev/null || true
cp "$STAGE/relayd" "$DIST/relayd"
cp "$STAGE/relay-companion" "$DIST/relay-companion"
systemctl --user start relayd.service 2>/dev/null || true

echo "==> Building Chrome MV3 extension..."
(cd "$ROOT/extension" && npm run build)
cp -r "$ROOT/extension/dist/"* "$STAGE/extension/"

cp "$ROOT/README.md" "$STAGE/" 2>/dev/null || true
cp "$ROOT/install.sh" "$STAGE/" 2>/dev/null || true

echo "==> Creating release archive..."
(cd "$DIST" && tar -czf "relay-v1.0.0-linux-amd64.tar.gz" "relay-v1.0.0-linux-amd64")

echo "==> Generating SHA256SUMS..."
(cd "$DIST" && sha256sum relayd relay-companion relay-v1.0.0-linux-amd64.tar.gz > SHA256SUMS)

echo "==> Generating SBOM..."
python3 - "$ROOT" "$DIST/sbom.json" <<'PY'
import json, sys, pathlib
from datetime import datetime, timezone

root = pathlib.Path(sys.argv[1])
out = pathlib.Path(sys.argv[2])

go_mod = (root / "companion" / "go.mod").read_text()
pkg_lock = json.loads((root / "extension" / "package-lock.json").read_text())

sbom = {
    "spdxVersion": "SPDX-2.3",
    "name": "relay-v1.0.0",
    "created": datetime.now(timezone.utc).isoformat(),
    "packages": {
        "companion_go_mod": [ln.strip() for ln in go_mod.splitlines() if ln.strip() and not ln.startswith("module") and not ln.startswith("go ")],
        "extension_npm": list(pkg_lock.get("packages", {}).keys()),
    },
}
out.write_text(json.dumps(sbom, indent=2))
PY

echo "==> Packaging complete:"
ls -lh "$DIST"
