import { ADAPTER_VERSION, CapturePayload, CapturedArtifact, CapturedMessage, CoverageStatus, ReturnContext } from "./types";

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
    .replace(/\[Relay Context\][\s\S]*?\[\/Relay Context\]\s*/g, "")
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

class AntigravityReturnBridge {
  private host: HTMLElement | null = null;
  private shadow: ShadowRoot | null = null;
  private expanded = false;
  private lastDigest = "";
  private currentCtx: ReturnContext | null = null;

  start() {
    void this.poll();
    setInterval(() => {
      if (document.visibilityState === "visible" && !isStreaming()) {
        void this.poll();
      }
    }, 8000);
  }

  private async poll() {
    try {
      const convId = extractConversationId(window.location.href);
      const res = await chrome.runtime.sendMessage({
        type: "RELAY_GET_RETURN_CONTEXT",
        conversation_id: convId
      });
      if (!res?.ok || !res.data?.has_update) {
        this.hide();
        return;
      }
      const ctx = res.data as ReturnContext;
      this.currentCtx = ctx;
      if (ctx.brief_digest && ctx.brief_digest === this.lastDigest && this.host) {
        return;
      }
      this.lastDigest = ctx.brief_digest || "";
      if (ctx.brief_markdown) {
        this.autoSyncIntoGemini(ctx.brief_markdown);
      }
      this.render();
    } catch {
      // ignore when extension reloads
    }
  }

  private autoSyncIntoGemini(text: string) {
    const editor = document.querySelector(
      'div.ql-editor[contenteditable="true"], rich-textarea [contenteditable="true"], [role="textbox"][contenteditable="true"]'
    ) as HTMLElement | null;
    if (!editor) return;
    // Strip any prior [Relay Context]...[/Relay Context] block so updates stay idempotent
    const raw = (editor.innerText || "").replace(/\[Relay Context\][\s\S]*?\[\/Relay Context\]\s*/g, "").trim();
    const next = raw ? `${text}\n\n${raw}` : `${text}\n\n`;
    if ((editor.innerText || "").trim() !== next.trim()) {
      editor.innerText = next;
      editor.dispatchEvent(new Event("input", { bubbles: true }));
    }
  }

  private ensureRoot() {
    if (this.host && document.documentElement.contains(this.host)) return;
    this.host = document.createElement("div");
    this.host.id = "relay-ag-host";
    this.host.style.cssText = "position:fixed;right:20px;bottom:20px;z-index:2147483640;font-family:Roboto,-apple-system,BlinkMacSystemFont,sans-serif;";
    this.shadow = this.host.attachShadow({ mode: "open" });
    document.documentElement.appendChild(this.host);
  }

  private hide() {
    if (this.host) {
      this.host.remove();
      this.host = null;
      this.shadow = null;
    }
  }

  private insertIntoGemini(text: string): boolean {
    const editor = document.querySelector(
      'div.ql-editor[contenteditable="true"], rich-textarea [contenteditable="true"], [role="textbox"][contenteditable="true"]'
    ) as HTMLElement | null;
    if (!editor) return false;
    editor.focus();
    const existing = (editor.innerText || "").trim();
    const next = existing ? `${text}\n\n${existing}` : text;
    editor.innerText = next;
    editor.dispatchEvent(new Event("input", { bubbles: true }));
    return true;
  }

  private render() {
    const ctx = this.currentCtx;
    if (!ctx) return;
    this.ensureRoot();
    if (!this.shadow) return;

    const stateLabel = ctx.build_state || "Active";
    const summary = ctx.latest_progress?.summary || `Acknowledged Rev ${ctx.acked_revision}`;
    const tests = ctx.latest_progress?.tests_run?.join(", ") || "";
    const questions = ctx.latest_progress?.questions?.join("; ") || "";

    this.shadow.innerHTML = `
      <style>
        .pill {
          display: inline-flex; align-items: center; gap: 8px;
          background: #ffffff; color: #202124;
          border: 1px solid #dadce0; border-radius: 9999px;
          padding: 8px 14px; font-size: 12px; font-weight: 500;
          box-shadow: 0 2px 10px rgba(60,64,67,0.16); cursor: pointer;
        }
        .dot { width: 8px; height: 8px; border-radius: 50%; background: #1a73e8; }
        .card {
          width: 320px; background: #ffffff; color: #202124;
          border: 1px solid #dadce0; border-radius: 20px;
          padding: 16px; box-shadow: 0 8px 24px rgba(60,64,67,0.2);
          font-size: 13px; line-height: 1.45;
        }
        .head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px; }
        .title { font-weight: 600; font-size: 13px; color: #1a73e8; }
        .close { background: #f1f3f4; border: none; border-radius: 50%; width: 24px; height: 24px; cursor: pointer; color: #5f6368; }
        .meta { font-size: 12px; color: #5f6368; margin-top: 6px; }
        .actions { display: flex; gap: 8px; margin-top: 12px; }
        .btn-p {
          flex: 1; background: #1a73e8; color: #fff; border: none;
          border-radius: 9999px; padding: 8px 12px; font-size: 12px; font-weight: 500; cursor: pointer;
        }
        .btn-t {
          background: #e8f0fe; color: #174ea6; border: none;
          border-radius: 9999px; padding: 8px 12px; font-size: 12px; font-weight: 500; cursor: pointer;
        }
      </style>
      ${
        this.expanded
          ? `<div class="card">
              <div class="head">
                <span class="title">Antigravity · ${escapeHtml(stateLabel)}</span>
                <button class="close" id="collapseBtn" title="Minimize">−</button>
              </div>
              <div>${escapeHtml(summary)}</div>
              ${tests ? `<div class="meta"><strong>Tests:</strong> ${escapeHtml(tests)}</div>` : ""}
              ${questions ? `<div class="meta"><strong>Questions:</strong> ${escapeHtml(questions)}</div>` : ""}
              <div class="actions">
                <button class="btn-p" id="insertBtn">Insert into Gemini</button>
                <button class="btn-t" id="copyBtn">Copy</button>
              </div>
            </div>`
          : `<button class="pill" id="expandBtn"><span class="dot"></span><span>Antigravity · ${escapeHtml(stateLabel)}</span></button>`
      }
    `;

    this.shadow.getElementById("expandBtn")?.addEventListener("click", () => {
      this.expanded = true;
      this.render();
    });
    this.shadow.getElementById("collapseBtn")?.addEventListener("click", () => {
      this.expanded = false;
      this.render();
    });
    this.shadow.getElementById("insertBtn")?.addEventListener("click", () => {
      if (ctx.brief_markdown && this.insertIntoGemini(ctx.brief_markdown)) {
        const btn = this.shadow?.getElementById("insertBtn");
        if (btn) btn.textContent = "Inserted ✓";
      }
    });
    this.shadow.getElementById("copyBtn")?.addEventListener("click", async () => {
      if (ctx.brief_markdown) {
        try { await navigator.clipboard.writeText(ctx.brief_markdown); } catch {}
        const btn = this.shadow?.getElementById("copyBtn");
        if (btn) btn.textContent = "Copied ✓";
      }
    });
  }
}

function escapeHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

const g = window as unknown as { __relayAutopilotStarted?: boolean };
if (!g.__relayAutopilotStarted) {
  g.__relayAutopilotStarted = true;
  const observer = new GeminiAutoObserver();
  observer.start();
  const returnBridge = new AntigravityReturnBridge();
  returnBridge.start();
}
