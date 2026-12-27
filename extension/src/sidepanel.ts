const statusChip = document.getElementById("statusChip")!;
const statusChipText = document.getElementById("statusChipText")!;
const companionState = document.getElementById("companionState")!;
const captureMode = document.getElementById("captureMode")!;
const agState = document.getElementById("agState")!;
const queueState = document.getElementById("queueState")!;
const pauseBtn = document.getElementById("pauseBtn") as HTMLButtonElement;

let isPaused = false;

async function fetchStatusWithRetry(retries = 2): Promise<any> {
  for (let i = 0; i <= retries; i++) {
    try {
      const res = await chrome.runtime.sendMessage({ type: "RELAY_GET_STATUS" });
      if (res !== undefined) {
        return res;
      }
    } catch (err) {
      if (i === retries) {
        return { ok: false, error: String((err as Error)?.message || err) };
      }
    }
    await new Promise(r => setTimeout(r, 400));
  }
  return { ok: false, error: "Background worker unavailable" };
}

async function loadStatus() {
  const res = await fetchStatusWithRetry();
  const queued = typeof res?.queued_count === "number" ? res.queued_count : 0;
  queueState.textContent = queued > 0 ? `${queued} pending` : "Empty";

  if (res?.ok && res.data) {
    isPaused = Boolean(res.data.paused);
    companionState.textContent = `relayd v${res.data.version || "2.0.0"}`;
    captureMode.textContent = isPaused ? "Paused" : "Automatic";
    agState.textContent = String(res.data.antigravity_state || "Idle");
    pauseBtn.textContent = isPaused ? "Resume" : "Pause";
    pauseBtn.disabled = false;

    statusChip.className = isPaused ? "status-chip paused" : "status-chip connected";
    statusChipText.textContent = isPaused ? "Paused" : "Connected";
  } else {
    companionState.textContent = res?.error || "Disconnected";
    captureMode.textContent = "Unavailable";
    agState.textContent = "—";
    pauseBtn.disabled = true;

    statusChip.className = "status-chip error";
    statusChipText.textContent = "Disconnected";
  }
}

pauseBtn.addEventListener("click", async () => {
  pauseBtn.disabled = true;
  try {
    await chrome.runtime.sendMessage({ type: "RELAY_SET_PAUSED", paused: !isPaused });
    await loadStatus();
  } finally {
    pauseBtn.disabled = false;
  }
});

loadStatus().catch(() => {});
setInterval(() => {
  loadStatus().catch(() => {});
}, 5000);
