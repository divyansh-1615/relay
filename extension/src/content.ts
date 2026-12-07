import { ADAPTER_VERSION, CapturePayload, CapturedArtifact, CapturedMessage, CoverageStatus } from "./types";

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
  const streamingEl = document.querySelector('[data-is-streaming="true"], .response-streaming');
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
      reason: "Older messages may remain unloaded above the current scroll position. Load older messages and retry for a complete handoff."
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
      coverage_reason: "Gemini is currently streaming a response. Wait for generation to finish and retry.",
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

if (!(window as unknown as { __relayListenerRegistered?: boolean }).__relayListenerRegistered) {
  (window as unknown as { __relayListenerRegistered?: boolean }).__relayListenerRegistered = true;
  chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
    if (msg?.type === "RELAY_CAPTURE") {
      captureGeminiConversation()
        .then(payload => sendResponse({ ok: true, payload }))
        .catch(err => sendResponse({ ok: false, error: String(err) }));
      return true;
    }
    return false;
  });
}
