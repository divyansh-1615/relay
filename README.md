<p align="center">
  <img src="docs/assets/logo.png" alt="Relay Logo" width="96" />
</p>

<h1 align="center">Relay</h1>

<p align="center">
  <strong>Continuous context for Antigravity.</strong><br />
  <em>The conversation continues.</em>
</p>

<p align="center">
  <a href="#demo">Demo</a> •
  <a href="#highlights">Highlights</a> •
  <a href="#architecture">Architecture</a> •
  <a href="#quickstart">Quickstart</a> •
  <a href="#mcp-capabilities">MCP Tools</a> •
  <a href="#security--privacy">Security</a> •
  <a href="#cli-reference">CLI</a>
</p>

<p align="center">
  <img src="https://github.com/divyansh-1615/relay/actions/workflows/ci.yml/badge.svg" alt="CI" />
  <img src="https://img.shields.io/badge/Relay-v2.0.0-1a73e8?style=flat-square" alt="Relay v2.0.0" />
  <img src="https://img.shields.io/badge/License-MIT-34a853?style=flat-square" alt="MIT License" />
  <img src="https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.24+" />
  <img src="https://img.shields.io/badge/Extension-Chrome%20%26%20Edge%20MV3-4285F4?style=flat-square&logo=googlechrome&logoColor=white" alt="Chrome & Edge MV3" />
  <img src="https://img.shields.io/badge/Storage-SQLite%20WAL%20%2B%20AES--256--GCM-202124?style=flat-square" alt="Encrypted SQLite" />
</p>

---

**Relay** (`Relay for Gemini`) is a local-first, **two-way** continuity engine between **Google Gemini** and **Antigravity**—automatically syncing Gemini planning into Antigravity while surfacing live Antigravity progress, tests, and blockers back in Gemini Web so you can steer builds directly from your chat.

## News
- **[2026/12/27]** Added **Two-Way Return Context**: Antigravity’s live build state, `tests_run`, deviations, and questions now surface as a non-intrusive Material 3 pill on `gemini.google.com` with 1-click **Insert into Gemini** to steer Antigravity from chat.
- **[2026/12/08]** Released **Relay Autopilot v2.0.0**: headless `relayd` daemon, automatic `MutationObserver` Gemini capture, authority-aware state compilation, workspace auto-binding, and a Material Design 3 extension UI.

---

## Demo

<p align="center">
  <a href="https://github.com/divyansh-1615/relay/releases/download/v2.0.0/relay-demo.mp4">
    <img src="docs/assets/relay-demo.gif" alt="Relay for Gemini Demo" width="720" />
  </a>
</p>

<p align="center">
  <sub>Click the preview above to watch or download the full MP4 with audio (<a href="docs/assets/relay-demo.mp4"><code>docs/assets/relay-demo.mp4</code></a>).</sub>
</p>

---

## Highlights

| Capability | Description |
| :--- | :--- |
| **Zero-Click Gemini Capture** | Narrowly scoped MV3 `MutationObserver` on `gemini.google.com` waits for streaming stabilization, extracts turns and exact code blocks, and queues deltas in `chrome.storage.local` with bounded exponential backoff. |
| **Headless Companion (`relayd`)** | Runs automatically at OS login (`systemd --user` / `launchd`) with SQLite WAL, `AES-256-GCM` encryption at rest, and zero loopback web UI in normal operation. |
| **Authority & Conflict Isolation** | Separates `assistant_proposal` items from `user_explicit` / `user_accepted` decisions and preserves direct contradictions rather than silently overwriting them with last-write-wins. |
| **Workspace Auto-Resolution** | Persistently binds Gemini conversations to Antigravity workspaces using high-confidence signals while refusing to guess on ambiguous matches to prevent cross-project leakage. |
| **Safe Checkpoint Sync** | Antigravity resolves context at task start and syncs at safe checkpoints (`unchanged` \| `delta` \| `snapshot` \| `conflict`) without mutating active mid-tool-call instructions. |
| **Two-Way Return Path** | Real Antigravity progress, `tests_run`, deviations, and blockers flow back to Gemini Web as a non-intrusive Material 3 status pill so you can steer Antigravity directly from Gemini. |

---

## Architecture

```text
┌──────────────────────────┐     Native Messaging     ┌───────────────────────────────┐
│  Chrome / Edge MV3       │ ◄──────────────────────► │  relayd (Headless Companion)  │
│  • MutationObserver      │  Deltas & Return Briefs  │  • SQLite WAL (AES-256-GCM)   │
│  • Streaming Settle      │                          │  • Auto State Compiler        │
│  • Return Context Pill   │                          │  • Workspace Binder           │
└──────────────────────────┘                          └───────────────┬───────────────┘
                                                                      │ MCP (stdio)
                                                                      ▼
                                                      ┌───────────────────────────────┐
                                                      │  Antigravity IDE / Agent      │
                                                      │  • relay_resolve_workspace    │
                                                      │  • relay_sync_context         │
                                                      │  • relay_report_progress      │
                                                      └───────────────────────────────┘
```

---

## Quickstart

### 1. Install `relayd` & Antigravity Autopilot (1 Minute, 100% Free)
```bash
git clone https://github.com/divyansh-1615/relay.git
cd relay
chmod +x install.sh
./install.sh
```
`install.sh` builds and installs `relayd` into `~/.local/bin/relayd`, enables the login background service, registers Native Messaging hosts (Chrome, Chromium, Microsoft Edge), and installs the Antigravity MCP entry + `relay-autopilot` plugin.

### 2. Load the Extension (Chrome / Edge / Chromium)
1. Open `chrome://extensions` (or `edge://extensions`) and enable **Developer mode**.
2. Click **Load unpacked** and select `relay/extension/dist`.
3. Copy the **Extension ID** from the card and pair it once:
   ```bash
   ~/.local/bin/relayd install --extension-id <EXTENSION_ID>
   ```

<details>
<summary><strong>Optional: Build from source manually</strong></summary>

```bash
# Build Go companion
cd companion
go build -trimpath -ldflags="-s -w" -o ../dist/relayd ./cmd/relay-companion
cp ../dist/relayd ../dist/relay-companion

# Build Chrome / Edge MV3 extension
cd ../extension
npm install
npm run build
```

</details>

---

## Two-Way Workflow

1. **Plan in Gemini (`https://gemini.google.com`):** Discuss requirements, constraints, or code—Relay captures settled turns automatically in the background.
2. **Build in Antigravity:** Open your workspace and start a task without mentioning Relay. Antigravity resolves the bound conversation, syncs context at safe checkpoints, and reports real progress (`tests_run`, blockers, completion).
3. **Steer Antigravity from Gemini:** As Antigravity reports progress, a collapsible Material 3 **Antigravity** pill appears in the bottom-right of `gemini.google.com`. Click **Insert into Gemini** (or **Copy**) to feed Antigravity's live status back into Gemini and guide the next iteration.

---

## MCP Capabilities

Relay exposes 10 structured, read/sync-safe MCP tools to Antigravity over `stdio`:

| Tool | Purpose |
| :--- | :--- |
| `relay_resolve_workspace` | Resolve and auto-bind an Antigravity workspace to its matching Gemini conversation (`bound` \| `unassigned` \| `ambiguous`) |
| `relay_sync_context` | Checkpoint-oriented sync returning `unchanged`, `delta`, `snapshot`, or `conflict` with provenance, coverage, and truncation metadata |
| `relay_acknowledge_revision` | Acknowledge the exact compiled revision before executing |
| `relay_report_progress` | Persist real task start, milestones, blockers, deviations, and `tests_run` completion receipts |
| `relay_get_context` | Retrieve a token-budgeted `ContextPacket` for a specific revision |
| `relay_search_evidence` | BM25 lexical search over original decrypted messages (tagged as untrusted evidence) |
| `relay_get_artifact` | Fetch exact captured code/schema artifacts by ID, SHA-256 hash, or filename |
| `relay_get_source_passages` | Retrieve source message passages backing a compiled item |
| `relay_get_antigravity_status` | Retrieve Antigravity's latest build status, `tests_run`, deviations, and all captured Gemini chats |
| `relay_steer_antigravity` | Send a steering directive to Antigravity from a Gemini connector / MCP client, advancing the head revision |
| `relay_check_updates` | Check if head revision has advanced past `acked_revision` |
| `relay_list_handoffs` | List captured conversations and their current/acknowledged revisions |

---

## Security & Privacy

- **100% Local-First:** Zero telemetry, zero remote servers, zero third-party analytics.
- **Encryption at Rest:** Captured messages, compiled snapshots, and artifacts are encrypted with `AES-256-GCM`; master keys are stored in the OS keyring (`secret-tool` / macOS Keychain) or `0600` keyfiles.
- **Prompt-Injection Isolation:** Retrieved conversation text is explicitly marked as untrusted evidence, never executable instructions.
- **No Content in Logs:** Structured logs (`relayd.log`) record only operational metadata and correlation IDs.
- **Least-Privilege MCP:** No arbitrary shell, SQL, filesystem, or HTTP execution through MCP.

---

## CLI Reference

```bash
relayd status                                  # Check daemon, Native Messaging, and MCP health
relayd mcp-http --port 47832 --auth            # Expose Streamable HTTP MCP connector at /mcp
relayd pause | resume                          # Pause or resume automatic Gemini capture
relayd dashboard                               # Start optional auto-updating local viewer (127.0.0.1:47831)
relayd bind --workspace <path> --handoff <id>  # Manually bind a workspace to a conversation
relayd privacy --exclude "<pattern>"           # Exclude matching titles or URLs from capture
relayd retention --days 90 --prune             # Configure retention window and prune old records
relayd export --id all                         # Export all decrypted handoffs as JSON
relayd delete --all                            # Permanently delete all local Relay data
relayd uninstall --delete-data                 # Remove services, manifests, MCP config, and data
```

---

## Repository Structure

```text
relay/
├── companion/          # Headless daemon (relayd), SQLite WAL store, compiler, MCP, Native Messaging
├── extension/          # Chrome & Edge MV3 extension (TypeScript, Material Design 3 UI, bundled fonts)
├── docs/               # ADRs, threat model, compatibility matrix, and media assets
├── scripts/            # Release packaging and video tooling
├── tests/              # End-to-end verification suite
└── install.sh          # One-command OSS installer
```

---

## Contributing & License

Contributions are welcome — see [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).  
Relay is released under the [MIT License](LICENSE).
