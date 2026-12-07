const companionState = document.getElementById("companionState")!;
const statusBox = document.getElementById("statusBox")!;
const handoffBtn = document.getElementById("handoffBtn") as HTMLButtonElement;
const retryBtn = document.getElementById("retryBtn") as HTMLButtonElement;

function showStatus(kind: "ok" | "warn" | "err", text: string) {
  statusBox.className = `status visible ${kind}`;
  statusBox.textContent = text;
}

async function checkCompanion() {
  companionState.textContent = "Checking local companion...";
  const res = await chrome.runtime.sendMessage({ type: "RELAY_PING_COMPANION" });
  if (res?.ok) {
    companionState.textContent = "Local companion running";
    companionState.style.color = "var(--success)";
  } else {
    companionState.textContent = `Companion disconnected: ${res?.error || "unavailable"}`;
    companionState.style.color = "var(--danger)";
  }
}

handoffBtn.addEventListener("click", async () => {
  handoffBtn.disabled = true;
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (!tab?.id || !tab.url?.startsWith("https://gemini.google.com/")) {
      showStatus("err", "Open a Gemini conversation at gemini.google.com first.");
      return;
    }

    let cap: { ok?: boolean; payload?: any; error?: string } | undefined;
    try {
      cap = await chrome.tabs.sendMessage(tab.id, { type: "RELAY_CAPTURE" });
    } catch {
      // Tab was likely open before extension load/reload; inject content.js on demand.
      await chrome.scripting.executeScript({
        target: { tabId: tab.id },
        files: ["content.js"]
      });
      cap = await chrome.tabs.sendMessage(tab.id, { type: "RELAY_CAPTURE" });
    }
    if (!cap?.ok || !cap.payload) {
      showStatus("err", cap?.error || "Capture failed.");
      return;
    }

    if (cap.payload.coverage === "FAILED") {
      showStatus("err", cap.payload.coverage_reason);
      return;
    }

    const saved = await chrome.runtime.sendMessage({
      type: "RELAY_SEND_CAPTURE",
      payload: cap.payload
    });
    if (!saved?.ok) {
      showStatus("err", saved?.error || "Failed to store capture in local companion.");
      return;
    }

    const kind = cap.payload.coverage === "COMPLETE" ? "ok" : "warn";
    showStatus(
      kind,
      `Captured ${cap.payload.loaded_count} messages (${cap.payload.coverage}). ${cap.payload.coverage_reason}`
    );
  } catch (err) {
    showStatus("err", String(err));
  } finally {
    handoffBtn.disabled = false;
  }
});

retryBtn.addEventListener("click", () => {
  checkCompanion().catch(err => showStatus("err", String(err)));
});

checkCompanion().catch(() => {});
