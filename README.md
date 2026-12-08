<div align="center">
  <img src="docs/assets/logo.png" alt="Relay Logo" width="88" height="88" />
  <h1>Relay</h1>
  <p><strong>Continuous context for Antigravity.</strong><br />
  <em>The conversation continues.</em></p>

  <p>
    <img src="https://img.shields.io/badge/version-2.0.0-1a73e8?style=flat-square" alt="Version 2.0.0" />
    <img src="https://img.shields.io/badge/license-MIT-34a853?style=flat-square" alt="MIT License" />
    <img src="https://img.shields.io/badge/go-1.24+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/chrome%20%26%20edge-MV3-4285F4?style=flat-square&logo=googlechrome&logoColor=white" alt="Chrome & Edge MV3" />
    <img src="https://img.shields.io/badge/protocol-MCP%20%2B%20Native%20Messaging-202124?style=flat-square" alt="MCP" />
  </p>
</div>

---

**Relay for Gemini** keeps Gemini planning and Antigravity builds aligned with local, revision-aware project context—with **zero copy-pasting**, **zero cloud servers**, and **zero manual handoff buttons**.

## Demo

<div align="center">
  <video src="https://github.com/divyansh-1615/relay/raw/main/docs/assets/relay-demo.mp4" controls muted width="720"></video>
  <p><sub>If the inline player does not render in your viewer, <a href="docs/assets/relay-demo.mp4">watch or download the demo video directly</a>.</sub></p>
</div>

---

## Why Relay?

Developers frequently plan architecture, constraints, and edge cases in **Google Gemini** and then switch to **Antigravity** to implement. Manually copying prompts across tools loses decisions, mixes assistant suggestions with user requirements, and goes stale mid-build.

Relay bridges both environments automatically:

- **Zero-Click Gemini Observation:** A narrowly scoped MV3 `MutationObserver` on `gemini.google.com` waits for streaming responses to settle, extracts turns and exact code blocks, and queues deltas locally.
- **Headless Local Daemon (`relayd`):** Starts at OS login (`systemd --user` / `launchd`), persists state in **SQLite WAL** encrypted at rest (`AES-256-GCM`), and requires no loopback web UI in normal operation.
- **Deterministic State Compilation:** Automatically advances immutable revisions, isolates `assistant_proposal` items from `user_explicit` / `user_accepted` requirements, and preserves direct contradictions instead of silently overwriting them.
- **Workspace Resolution & Safe Checkpoints:** Antigravity automatically resolves the active workspace (`relay_resolve_workspace`) and syncs deltas at safe checkpoints (`relay_sync_context`) via **MCP**.

---

## Architecture

```text
┌─────────────────────────┐      Native Messaging      ┌──────────────────────────────┐
│  Chrome / Edge MV3      │ ─────────────────────────► │  relayd (Headless Companion) │
│  MutationObserver       │   Bounded JSON + Backoff   │  • SQLite WAL (AES-256-GCM)  │
│  chrome.storage.local   │                            │  • Auto State Compiler       │
└─────────────────────────┘                            │  • Workspace Binder          │
                                                       └──────────────┬───────────────┘
                                                                      │ MCP (stdio)
                                                                      ▼
                                                       ┌──────────────────────────────┐
                                                       │  Antigravity IDE / Agent     │
                                                       │  • relay_resolve_workspace   │
                                                       │  • relay_sync_context        │
                                                       │  • relay_report_progress     │
                                                       └──────────────────────────────┘
```

---

## Quickstart (1 Minute, 100% Free)

### 1. Clone & Install `relayd`
```bash
git clone https://github.com/divyansh-1615/relay.git
cd relay
chmod +x install.sh
./install.sh
```
`install.sh` builds/installs `relayd` to `~/.local/bin/relayd`, enables the background login service, registers Native Messaging hosts (Chrome, Chromium, Microsoft Edge), and configures Antigravity MCP + the `relay-autopilot` plugin.

### 2. Load the Browser Extension (Chrome / Edge / Chromium)
1. Open `chrome://extensions` (or `edge://extensions`) and enable **Developer mode**.
2. Click **Load unpacked** and select `relay/extension/dist`.
3. Copy the **Extension ID** from the card and pair it once:
   ```bash
   ~/.local/bin/relayd install --extension-id <EXTENSION_ID>
   ```

---

## Daily Workflow

1. **Plan in Gemini (`https://gemini.google.com`):** Discuss requirements, constraints, or code—Relay captures settled turns automatically in the background.
2. **Build in Antigravity:** Open your workspace and start a task without mentioning Relay. Antigravity automatically resolves the bound conversation and syncs context at task start and safe checkpoints.
3. **Optional Local Dashboard:** Run `relayd dashboard` and visit `http://127.0.0.1:47831` whenever you want to inspect or edit stored context (auto-refreshes every 2 seconds).

---

## CLI Reference

| Command | Description |
| :--- | :--- |
| `relayd status` | Show daemon health, key source, Native Messaging, and MCP status |
| `relayd pause` / `relayd resume` | Pause or resume automatic Gemini capture |
| `relayd dashboard` | Start optional live-updating local web viewer (`127.0.0.1:47831`) |
| `relayd bind --workspace <path> --handoff <id>` | Manually bind a workspace to a specific conversation |
| `relayd privacy --exclude "<pattern>"` | Exclude matching conversation titles or URLs from capture |
| `relayd retention --days 90 --prune` | Configure retention window and prune expired records |
| `relayd export --id all` | Export all decrypted handoffs and artifacts as JSON |
| `relayd delete --all` | Permanently delete all local Relay data |
| `relayd uninstall --delete-data` | Remove services, manifests, MCP config, and local data |

---

## Security & Privacy

- **100% Local-First:** Zero telemetry, zero remote servers, zero third-party analytics.
- **Encryption at Rest:** Conversation content and code artifacts are encrypted with `AES-256-GCM`; keys are stored in the OS keyring (`secret-tool` / macOS Keychain) or `0600` keyfiles.
- **Prompt-Injection Isolation:** Captured conversation text is marked as untrusted evidence (`relay_search_evidence`), never executable instructions.
- **Strict Boundaries:** Logs never record conversation bodies; MCP exposes no arbitrary shell, SQL, filesystem, or HTTP execution.

---

## Repository Layout

```text
relay/
├── companion/          # Go headless daemon (relayd), SQLite store, compiler, MCP, Native Messaging
├── extension/          # Chrome & Edge MV3 extension (TypeScript, Material Design 3 UI, bundled fonts)
├── docs/               # Architecture decision records, threat model, compatibility matrix, assets
├── scripts/            # Release packaging and media tooling
├── tests/              # End-to-end verification scripts
└── install.sh          # One-command OSS installer
```

---

## License

Licensed under the [MIT License](LICENSE).
