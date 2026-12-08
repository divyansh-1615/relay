# Privacy Policy — Relay for Gemini

**Effective Date:** December 8, 2026  
**Product:** Relay (`Relay for Gemini`)

## 1. Local-First Architecture (Zero Cloud Collection)
Relay is a 100% local-first companion extension. **Relay does not operate remote servers, does not collect telemetry, and never transmits your Gemini conversations, code snippets, or browsing data to any third party.**

## 2. Data Processed Locally
When you open `https://gemini.google.com/*`:
- The extension observes visible conversation turns and code blocks in the active Gemini chat.
- Captured turns are queued briefly in `chrome.storage.local` and delivered over **Chrome/Edge Native Messaging** directly to your locally installed `relayd` daemon.
- `relayd` stores data locally on your machine in an encrypted SQLite database (`AES-256-GCM`) with owner-only file permissions (`0700` / `0600`) and OS keyring protection where available.

## 3. Data Never Collected
Relay **never** reads, stores, or transmits:
- Cookies, authentication tokens, or `Authorization` headers
- Passwords, payment details, or unrelated browser tabs/history
- Personal analytics, crash telemetry, or advertising identifiers

## 4. User Control
You can pause capture at any time from the Relay side panel (`Pause`), exclude conversations by keyword via `relayd privacy --exclude <pattern>`, export all data (`relayd export`), or permanently delete all stored data (`relayd delete --all` / `relayd uninstall --delete-data`).
