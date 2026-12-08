# Store Listing & Publishing Guide — Chrome Web Store & Microsoft Edge Add-ons

## 1. Official Store Metadata
- **Product Name:** Relay
- **Extension Listing Title:** `Relay for Gemini`
- **Descriptor:** `Continuous context for Antigravity`
- **Tagline:** `The conversation continues.`
- **Short Store Description (132-char limit, exact: 92 chars):**
  `Keeps Gemini planning and Antigravity builds aligned with local, revision-aware project context.`
- **Category:** Developer Tools
- **Supported Languages:** English (Primary)

## 2. Detailed Store Description (ASO-Optimized, Policy-Compliant)
> **The conversation continues.**
>
> **Relay for Gemini** — *Continuous context for Antigravity* — keeps your Gemini web planning and your Antigravity IDE builds aligned with local, revision-aware project context.
>
> ### Why Relay?
> Switching between architecture planning in Google Gemini and implementation in Antigravity usually means copy-pasting prompts, losing constraints, or working from stale decisions. Relay eliminates manual handoffs:
> - **Automatic Gemini Observation:** Passively detects settled turns and code blocks on `gemini.google.com` without interrupting streaming or auto-scrolling.
> - **Local-First & Encrypted:** Sends deltas over Native Messaging directly to your local `relayd` companion—stored in encrypted SQLite (`AES-256-GCM`), never on third-party servers.
> - **Revision-Aware Sync:** Tracks immutable revisions, separates assistant proposals from explicit user decisions, and preserves contradictions rather than silently overwriting them.
> - **Zero-Click Antigravity Integration:** Antigravity resolves your workspace and syncs context at task start and safe checkpoints via MCP.
> - **Minimal Material 3 Status Panel:** Clean status, pause/resume control, and outbound queue visibility—without cluttering your workflow.
>
> ### Requirements
> Requires the local `relayd` companion installed on your machine (Linux / macOS).

## 3. Single Purpose & Permission Justifications (For CWS / Edge Review)
- **Single Purpose Statement:**
  `Syncs visible conversation turns and code blocks from gemini.google.com to the user's local Relay companion daemon via Native Messaging so Antigravity can stay aligned with local project context.`
- **`host_permissions` (`https://gemini.google.com/*`):** Required to observe conversation turns and code blocks solely on Google Gemini web pages.
- **`nativeMessaging`:** Required to transmit captured deltas and status/pause commands directly to the user's local `relayd` binary without opening a public network port.
- **`storage`:** Required to maintain a bounded local outbound delta queue (`chrome.storage.local`) so updates are not lost if the companion restarts.
- **`alarms`:** Required by Manifest V3 service worker backoff retries when flushing queued deltas after temporary companion unavailability.
- **`sidePanel`:** Required to display the minimal Material Design 3 connection status and Pause/Resume control.
- **`tabs` & `scripting`:** Required solely to detect SPA route changes on `gemini.google.com` tabs and inject `content.js` into already-open Gemini tabs upon extension install/update.

## 4. Visual & Ranking Checklist (To Maximize Store Visibility & Featured Eligibility)
1. **Store Assets (Required for Featured Badge & Top Ranking):**
   - **Store Icon:** `128x128` PNG (`icons/icon128.png`)
   - **Screenshots (at least 3–5 at `1280x800` or `640x400`, PNG/JPEG, no alpha):**
     1. Gemini conversation side-by-side with the Material 3 Relay status panel (`Connected`).
     2. Antigravity automatically resolving and syncing the exact Gemini context via Relay MCP.
     3. Optional local `relayd dashboard` showing revision history and code artifacts.
   - **Small Promo Tile:** `440x280` PNG featuring the Relay logo + *"Relay for Gemini — The conversation continues."*
   - **Marquee Promo Tile (for Featured placement):** `1400x560` PNG.
2. **Chrome Web Store Featured Badge Criteria:**
   - Manifest V3 with minimal permissions & strict CSP (`script-src 'self'; object-src 'none';`).
   - Clear, accurate listing with high-res screenshots and a verified developer website/privacy policy URL.
   - Fast, crash-free service worker with no remote code execution.
3. **Edge Add-ons Submission:**
   - Upload the exact same `dist/relay-for-gemini-store-v2.0.0.zip` to Microsoft Partner Center (Edge Add-ons).
   - Run `relayd install --extension-id <EDGE_EXTENSION_ID>` (or `relayd install --extension-id <CHROME_EXTENSION_ID>`)—`relayd` registers `com.relay.companion.json` for Chrome, Chromium, and Microsoft Edge automatically.
