# Compatibility Matrix

| Component | Target | Verification Status | Notes |
| --- | --- | --- | --- |
| OS | Linux (x86_64) | IN PROGRESS | Primary development & test host (`Linux 7.3.4-1-cachyos`) |
| OS | macOS | NOT STARTED | Cross-compilation possible; real installer & Antigravity not tested on macOS |
| OS | Windows | NOT STARTED | Cross-compilation possible; real installer & Antigravity not tested on Windows |
| Browser | Chromium / Chrome Desktop (MV3) | IN PROGRESS | `/usr/bin/chromium` installed |
| Gemini Web | `https://gemini.google.com/*` | IN PROGRESS | DOM adapter with honest coverage & safe failure |
| Antigravity | `1.5.6` (`~/.gemini/config/mcp_config.json`) | IN PROGRESS | Inspected installed version `1.5.6` and `mcp_config.json` schema |
