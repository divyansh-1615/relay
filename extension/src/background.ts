import {
  CapturePayload,
  MAX_MESSAGE_BYTES,
  MAX_QUEUE_ITEMS,
  NativeRequest,
  NativeResponse,
  PROTOCOL_VERSION,
  QueuedDelta
} from "./types";

const NATIVE_HOST_NAME = "com.relay.companion";
const QUEUE_STORAGE_KEY = "relay_delta_queue";
const FLUSH_ALARM_NAME = "relay_flush_queue";
const MAX_BACKOFF_MS = 60_000;

let flushing = false;
let retryTimer: number | null = null;

function sendNative(action: NativeRequest["action"], payload?: unknown): Promise<NativeResponse> {
  return new Promise((resolve, reject) => {
    const req: NativeRequest = {
      protocol_version: PROTOCOL_VERSION,
      action,
      request_id: crypto.randomUUID(),
      payload
    };
    chrome.runtime.sendNativeMessage(NATIVE_HOST_NAME, req, (response: NativeResponse) => {
      if (chrome.runtime.lastError) {
        reject(new Error(chrome.runtime.lastError.message || "Native host unavailable"));
        return;
      }
      if (!response || !response.ok) {
        reject(new Error(response?.error || "Companion returned an error"));
        return;
      }
      resolve(response);
    });
  });
}

async function loadQueue(): Promise<QueuedDelta[]> {
  try {
    if (!chrome.storage?.local) return [];
    const data = await chrome.storage.local.get(QUEUE_STORAGE_KEY);
    const raw = data[QUEUE_STORAGE_KEY];
    return Array.isArray(raw) ? (raw as QueuedDelta[]) : [];
  } catch {
    return [];
  }
}

async function saveQueue(queue: QueuedDelta[]): Promise<void> {
  if (!chrome.storage?.local) return;
  await chrome.storage.local.set({ [QUEUE_STORAGE_KEY]: queue });
}

function backoffDelayMs(attempts: number): number {
  const exp = Math.min(attempts, 6);
  return Math.min(MAX_BACKOFF_MS, 1000 * Math.pow(2, exp));
}

function scheduleRetry(delayMs: number) {
  if (retryTimer !== null) {
    clearTimeout(retryTimer);
    retryTimer = null;
  }
  if (delayMs < 30_000) {
    retryTimer = setTimeout(() => {
      retryTimer = null;
      void flushQueue();
    }, delayMs) as unknown as number;
  }
  const delayMinutes = Math.max(0.5, delayMs / 60_000);
  chrome.alarms?.create(FLUSH_ALARM_NAME, { delayInMinutes: delayMinutes });
}

async function enqueueDelta(payload: CapturePayload): Promise<{ queued: boolean; reason?: string }> {
  const encodedLen = new TextEncoder().encode(JSON.stringify(payload)).length;
  if (encodedLen > MAX_MESSAGE_BYTES) {
    return { queued: false, reason: `Delta exceeds ${MAX_MESSAGE_BYTES} byte limit` };
  }

  const id = payload.delta_id || `${payload.conversation_id}_${Date.now()}`;
  const queue = await loadQueue();
  if (queue.some(item => item.id === id)) {
    return { queued: true };
  }

  queue.push({
    id,
    payload,
    attempts: 0,
    next_retry_at: 0,
    created_at: Date.now()
  });

  while (queue.length > MAX_QUEUE_ITEMS) {
    queue.shift();
  }

  await saveQueue(queue);
  return { queued: true };
}

async function flushQueue(): Promise<void> {
  if (flushing) return;
  flushing = true;
  try {
    const queue = await loadQueue();
    if (queue.length === 0) return;

    const now = Date.now();
    const remaining: QueuedDelta[] = [];
    let earliestRetry = Infinity;

    for (let i = 0; i < queue.length; i++) {
      const item = queue[i];
      if (item.next_retry_at > now) {
        remaining.push(item);
        earliestRetry = Math.min(earliestRetry, item.next_retry_at);
        continue;
      }

      const action: NativeRequest["action"] = item.payload.is_delta ? "capture_delta" : "capture_handoff";
      try {
        await sendNative(action, item.payload);
      } catch {
        const nextAttempts = item.attempts + 1;
        const delay = backoffDelayMs(nextAttempts);
        const retryAt = Date.now() + delay;
        remaining.push({
          ...item,
          attempts: nextAttempts,
          next_retry_at: retryAt
        });
        earliestRetry = Math.min(earliestRetry, retryAt);
        // Preserve order for remaining items when companion is unreachable
        for (let j = i + 1; j < queue.length; j++) {
          remaining.push(queue[j]);
        }
        break;
      }
    }

    await saveQueue(remaining);
    if (remaining.length > 0 && earliestRetry < Infinity) {
      scheduleRetry(Math.max(1000, earliestRetry - Date.now()));
    }
  } finally {
    flushing = false;
  }
}

chrome.action.onClicked.addListener(async tab => {
  if (tab.id !== undefined) {
    await chrome.sidePanel.open({ tabId: tab.id });
  }
});

async function injectIntoExistingGeminiTabs() {
  try {
    if (!chrome.tabs?.query || !chrome.scripting?.executeScript) return;
    const tabs = await chrome.tabs.query({ url: "https://gemini.google.com/*" });
    for (const tab of tabs) {
      if (tab.id !== undefined) {
        chrome.scripting.executeScript({
          target: { tabId: tab.id },
          files: ["content.js"]
        }).catch(() => {});
      }
    }
  } catch {
    // ignore
  }
}

chrome.runtime.onStartup.addListener(() => {
  void injectIntoExistingGeminiTabs();
  void flushQueue();
});

chrome.runtime.onInstalled.addListener(() => {
  void injectIntoExistingGeminiTabs();
  void flushQueue();
});

chrome.tabs?.onUpdated.addListener((tabId, changeInfo, tab) => {
  if (changeInfo.url && tab.url?.startsWith("https://gemini.google.com/")) {
    chrome.tabs.sendMessage(tabId, { type: "RELAY_ROUTE_CHANGED", url: changeInfo.url }).catch(() => {
      chrome.scripting?.executeScript({
        target: { tabId },
        files: ["content.js"]
      }).catch(() => {});
    });
  }
});

chrome.alarms?.onAlarm.addListener(alarm => {
  if (alarm.name === FLUSH_ALARM_NAME) {
    void flushQueue();
  }
});

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg?.type === "RELAY_AUTO_DELTA") {
    enqueueDelta(msg.payload as CapturePayload)
      .then(res => {
        if (res.queued) {
          void flushQueue();
        }
        sendResponse({ ok: res.queued, error: res.reason });
      })
      .catch(err => sendResponse({ ok: false, error: String(err) }));
    return true;
  }

  if (msg?.type === "RELAY_GET_STATUS") {
    Promise.all([
      loadQueue(),
      sendNative("get_status").catch(err => ({ ok: false, error: String(err?.message || err || "Native host unavailable"), data: null }))
    ])
      .then(([queue, nativeRes]) => {
        sendResponse({
          ok: Boolean(nativeRes.ok),
          error: nativeRes.error,
          queued_count: queue.length,
          data: nativeRes.data
        });
      })
      .catch(err => {
        sendResponse({
          ok: false,
          error: String(err?.message || err || "Status check failed"),
          queued_count: 0,
          data: null
        });
      });
    return true;
  }

  if (msg?.type === "RELAY_SET_PAUSED") {
    sendNative("set_paused", { paused: Boolean(msg.paused) })
      .then(res => sendResponse({ ok: true, data: res.data }))
      .catch(err => sendResponse({ ok: false, error: String(err.message || err) }));
    return true;
  }

  if (msg?.type === "RELAY_GET_RETURN_CONTEXT") {
    sendNative("get_return_context", { conversation_id: String(msg.conversation_id || "") })
      .then(res => sendResponse({ ok: true, data: res.data }))
      .catch(err => sendResponse({ ok: false, error: String(err?.message || err) }));
    return true;
  }

  return false;
});
