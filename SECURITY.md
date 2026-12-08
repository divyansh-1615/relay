# Security Policy

## Local-First Security Architecture
- **Encryption at Rest:** Conversation messages, compiled snapshots, and code artifacts are encrypted using `AES-256-GCM`.
- **Key Storage:** Master keys are stored in the OS keyring (`secret-tool` on Linux, Keychain on macOS) or an owner-only (`0600`) keyfile.
- **No Cloud Telemetry:** Relay never transmits conversation data to external servers.
- **Native Messaging Origin Pinning:** `com.relay.companion.json` restricts access to the paired extension origin.
- **Prompt-Injection Isolation:** Captured conversation text is returned as untrusted evidence, never as executable instructions.

## Reporting a Vulnerability
Please report security issues privately via GitHub Security Advisories on `divyansh-1615/relay` rather than opening a public issue.
