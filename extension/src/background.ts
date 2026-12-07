import { NativeRequest, NativeResponse, PROTOCOL_VERSION } from "./types";

const NATIVE_HOST_NAME = "com.relay.companion";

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

chrome.action.onClicked.addListener(async tab => {
  if (tab.id !== undefined) {
    await chrome.sidePanel.open({ tabId: tab.id });
  }
});

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg?.type === "RELAY_PING_COMPANION") {
    sendNative("ping")
      .then(res => sendResponse({ ok: true, data: res.data }))
      .catch(err => sendResponse({ ok: false, error: String(err.message || err) }));
    return true;
  }

  if (msg?.type === "RELAY_SEND_CAPTURE") {
    sendNative("capture_handoff", msg.payload)
      .then(res => sendResponse({ ok: true, data: res.data }))
      .catch(err => sendResponse({ ok: false, error: String(err.message || err) }));
    return true;
  }

  return false;
});
