import { ADAPTER_VERSION, CapturePayload, CapturedArtifact, CapturedMessage, CoverageStatus } from "./types";

const SETTLE_DEBOUNCE_MS = 1200;
const STREAMING_RECHECK_MS = 600;

async function sha256Hex(text: string): Promise<string> {
  const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(buf))
    .map(b => b.toString(16).padStart(2, "0"))
    .join("");
}

function isStreaming(): boolean {
  const stopBtn = document.querySelector(
    'button[aria-label*="Stop" i], button[mattooltip*="Stop" i], .stop-generating-button'
  );
  if (stopBtn && (stopBtn as HTMLElement).offsetParent !== null) {
    return true;
  }
  const streamingEl = document.querySelector('[data-is-streaming="true"], .response-streaming, .loading-indicator');
  return Boolean(streamingEl);
}

function extractConversationId(urlStr: string): string {
  try {
    const u = new URL(urlStr);
    const parts = u.pathname.split("/").filter(Boolean);
    const appIdx = parts.indexOf("app");
    if (appIdx >= 0 && parts[appIdx + 1]) {
      return `gemini_${parts[appIdx + 1]}`;
    }
    if (parts.length > 0) {
      return `gemini_${parts[parts.length - 1]}`;
    }
  } catch {
    // ignore
  }
  return "gemini_active";
}

function extractFormattedText(root: Element): { text: string; blocks: Array<{ lang: string; code: string }> } {
  const blocks: Array<{ lang: string; code: string }> = [];
  const clone = root.cloneNode(true) as Element;

  // Remove UI chrome buttons/toolbars inside message containers
  clone.querySelectorAll("button, [role='toolbar'], .code-block-decoration, .copy-button, mat-icon").forEach(el => el.remove());

  clone.querySelectorAll("pre").forEach(pre => {
    const codeEl = pre.querySelector("code") || pre;
    const rawCode = codeEl.textContent || "";
    const langMatch = (codeEl.className || "").match(/language-([a-zA-Z0-9_+-]+)/);
    const lang = langMatch ? langMatch[1] : "";
    blocks.push({ lang, code: rawCode });
    pre.textContent = `\n\`\`\`${lang}\n${rawCode}\n\`\`\`\n`;
  });

  const text = (clone.textContent || "")
    .replace(/\u00a0/g, " ")
    .replace(/\n{3,}/g, "\n\n")
    .trim();

  return { text, blocks };
}

function detectCoverage(container: Element | null, loadedCount: number): { status: CoverageStatus; reason: string } {
  if (loadedCount === 0) {
    return {
      status: "FAILED",
      reason: "No Gemini conversation turns matched the supported DOM adapter."
    };
  }
  if (!container) {
    return {
      status: "UNKNOWN",
      reason: "Scrollable conversation container could not be verified."
    };
  }
  const hasLoadMore = Boolean(
    document.querySelector('button[aria-label*="older" i], button[aria-label*="earlier" i], .load-more-messages')
  );
  if (hasLoadMore || container.scrollTop > 40) {
    return {
      status: "PARTIAL",
      reason: "Older messages may remain unloaded above the current scroll position."
    };
  }
  if (container.scrollHeight <= container.clientHeight + 20) {
    return {
      status: "COMPLETE",
      reason: "All visible turns fit within the loaded conversation container without top truncation."
    };
  }
  return {
    status: "PARTIAL",
    reason: "Loaded messages captured. Completeness of long Gemini threads is not guaranteed without scrolling to the top."
  };
}

export async function captureGeminiConversation(): Promise<CapturePayload> {
  const start = performance.now();
  const now = new Date().toISOString();
  const url = window.location.href;
  const convId = extractConversationId(url);
  const title = (document.title || "Gemini Conversation").replace(/\s*-\s*Gemini\s*$/i, "").trim() || "Gemini Conversation";

  if (isStreaming()) {
    return {
      conversation_id: convId,
      conversation_url: url,
      title,
      workspace: "",
      coverage: "FAILED",
      coverage_reason: "Gemini is currently streaming a response.",
      loaded_count: 0,
      duration_ms: Math.round(performance.now() - start),
      adapter_version: ADAPTER_VERSION,
      messages: [],
      artifacts: []
    };
  }

  // Supported Gemini web turn selectors (no indiscriminate whole-page fallback)
  const turnNodes = Array.from(
    document.querySelectorAll("user-query, model-response, [data-message-author-role]")
  );

  if (turnNodes.length === 0) {
    return {
      conversation_id: convId,
      conversation_url: url,
      title,
      workspace: "",
      coverage: "FAILED",
      coverage_reason: "Capture adapter incompatible: no supported Gemini message elements found on this page.",
      loaded_count: 0,
      duration_ms: Math.round(performance.now() - start),
      adapter_version: ADAPTER_VERSION,
      messages: [],
      artifacts: []
    };
  }

  const messages: CapturedMessage[] = [];
  const artifacts: CapturedArtifact[] = [];
  const seenHashes = new Set<string>();

  for (let i = 0; i < turnNodes.length; i++) {
    const node = turnNodes[i];
    const tag = node.tagName.toLowerCase();
    const roleAttr = node.getAttribute("data-message-author-role");
    const role: "user" | "assistant" =
      tag === "user-query" || roleAttr === "user" ? "user" : "assistant";

    const contentRoot =
      node.querySelector(".query-text, .markdown, .model-response-text, message-content") || node;
    const { text, blocks } = extractFormattedText(contentRoot);
    if (!text) continue;

    const ordinal = messages.length + 1;
    const fingerprint = await sha256Hex(`${role}:${ordinal}:${text}`);
    const msgId = `msg_${fingerprint.slice(0, 12)}`;

    messages.push({
      id: msgId,
      ordinal,
      role,
      text,
      fingerprint,
      captured_at: now
    });

    for (let b = 0; b < blocks.length; b++) {
      const blk = blocks[b];
      if (!blk.code.trim()) continue;
      const hash = await sha256Hex(blk.code);
      if (seenHashes.has(hash)) continue;
      seenHashes.add(hash);
      artifacts.push({
        id: `art_${hash.slice(0, 12)}`,
        name: `snippet_${ordinal}_${b + 1}.${blk.lang || "txt"}`,
        language: blk.lang || "Text",
        media_type: "text/plain",
        hash,
        content: blk.code,
        source_msg_id: msgId,
        captured_at: now
      });
    }
  }

  const scroller =
    document.querySelector("infinite-scroller, main [data-test-id='chat-history']") ||
    turnNodes[0]?.parentElement ||
    null;

  const cov = detectCoverage(scroller, messages.length);

  return {
    conversation_id: convId,
    conversation_url: url,
    title,
    workspace: "",
    coverage: cov.status,
    coverage_reason: cov.reason,
    loaded_count: messages.length,
    duration_ms: Math.round(performance.now() - start),
    adapter_version: ADAPTER_VERSION,
    messages,
    artifacts
  };
}

class GeminiAutoObserver {
  private observer: MutationObserver | null = null;
  private settleTimer: number | null = null;
  private currentUrl = window.location.href;
  private lastDigestByConv = new Map<string, string>();
  private sentFingerprintsByConv = new Map<string, Map<number, string>>();
  private observedTarget: Element | null = null;

  start() {
    this.attachObserver();
    this.scheduleCheck(SETTLE_DEBOUNCE_MS);

    // Watch for SPA navigation changes
    window.addEventListener("popstate", () => this.onRouteMaybeChanged());
    chrome.runtime.onMessage.addListener(msg => {
      if (msg?.type === "RELAY_ROUTE_CHANGED") {
        this.onRouteMaybeChanged();
      }
    });
    setInterval(() => this.onRouteMaybeChanged(), 1000);
  }

  private onRouteMaybeChanged() {
    if (window.location.href !== this.currentUrl) {
      this.currentUrl = window.location.href;
      this.observedTarget = null;
      this.attachObserver();
      this.scheduleCheck(SETTLE_DEBOUNCE_MS);
    } else if (!this.observedTarget || !document.contains(this.observedTarget)) {
      this.attachObserver();
      this.scheduleCheck(SETTLE_DEBOUNCE_MS);
    }
  }

  private findScopedContainer(): Element | null {
    return (
      document.querySelector("infinite-scroller, main [data-test-id='chat-history'], main") ||
      document.querySelector("[role='main']")
    );
  }

  private attachObserver() {
    const target = this.findScopedContainer();
    if (!target || target === this.observedTarget) {
      return;
    }
    if (this.observer) {
      this.observer.disconnect();
    }
    this.observedTarget = target;
    this.observer = new MutationObserver(() => {
      this.scheduleCheck(SETTLE_DEBOUNCE_MS);
    });
    this.observer.observe(target, {
      childList: true,
      subtree: true,
      characterData: true
    });
  }

  private scheduleCheck(delayMs: number) {
    if (this.settleTimer !== null) {
      window.clearTimeout(this.settleTimer);
    }
    this.settleTimer = window.setTimeout(() => {
      this.settleTimer = null;
      void this.flushIfStable();
    }, delayMs);
  }

  private async flushIfStable() {
    if (isStreaming()) {
      this.scheduleCheck(STREAMING_RECHECK_MS);
      return;
    }

    const payload = await captureGeminiConversation();
    if (payload.coverage === "FAILED" && payload.messages.length === 0) {
      // Safe failure: do not send empty/broken captures as conversation updates.
      return;
    }

    const digestInput = payload.messages.map(m => `${m.ordinal}:${m.fingerprint}`).join("|");
    const fullDigest = await sha256Hex(`${payload.conversation_id}:${payload.title}:${digestInput}`);
    if (this.lastDigestByConv.get(payload.conversation_id) === fullDigest) {
      return;
    }

    const prevMap = this.sentFingerprintsByConv.get(payload.conversation_id);
    let outboundPayload: CapturePayload = payload;
    if (prevMap && prevMap.size > 0 && payload.messages.length >= prevMap.size) {
      const changed = payload.messages.filter(m => prevMap.get(m.ordinal) !== m.fingerprint);
      if (changed.length > 0 && changed.length < payload.messages.length) {
        const changedIds = new Set(changed.map(m => m.id));
        outboundPayload = {
          ...payload,
          is_delta: true,
          messages: changed,
          artifacts: payload.artifacts.filter(a => changedIds.has(a.source_msg_id))
        };
      }
    }

    outboundPayload.delta_id = (await sha256Hex(`${payload.conversation_id}:${fullDigest}`)).slice(0, 16);

    try {
      const res = await chrome.runtime.sendMessage({
        type: "RELAY_AUTO_DELTA",
        payload: outboundPayload
      });
      if (res?.ok) {
        this.lastDigestByConv.set(payload.conversation_id, fullDigest);
        const nextMap = new Map<number, string>();
        for (const m of payload.messages) {
          nextMap.set(m.ordinal, m.fingerprint);
        }
        this.sentFingerprintsByConv.set(payload.conversation_id, nextMap);
      }
    } catch {
      // Extension context may be reloading; next mutation or route check will retry.
    }
  }
}

const g = window as unknown as { __relayAutopilotStarted?: boolean };
if (!g.__relayAutopilotStarted) {
  g.__relayAutopilotStarted = true;
  const observer = new GeminiAutoObserver();
  observer.start();
}
