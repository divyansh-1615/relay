(() => {
  "use strict";

  const tokenMeta = document.querySelector('meta[name="relay-token"]');
  const token = tokenMeta ? tokenMeta.getAttribute("content") : "";

  async function api(path, options = {}) {
    const headers = {
      "Content-Type": "application/json",
      "X-Relay-Token": token,
      ...(options.headers || {})
    };
    const res = await fetch(path, { ...options, headers, credentials: "same-origin" });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(data.error || `Request failed (${res.status})`);
    }
    return data;
  }

  function applyConnectionUI(connections) {
    if (!Array.isArray(connections)) return;

    const summary = document.querySelector(".connection-summary");
    const comp = connections.find(c => c.service === "Local companion");
    if (summary && comp) {
      const dot = summary.querySelector(".status-dot");
      const label = summary.querySelector("span:last-child");
      const ok = comp.status === "running" || comp.status === "connected";
      if (dot) dot.style.background = ok ? "var(--success)" : "var(--danger)";
      if (label) label.textContent = ok ? "Local companion connected" : "Local companion disconnected";
    }

    const rows = document.querySelectorAll(".connection-row");
    rows.forEach(row => {
      const nameEl = row.querySelector(".connection-copy strong");
      const statusEl = row.querySelector(".connected-label");
      const detailEl = row.querySelector(".connection-copy small");
      if (!nameEl || !statusEl) return;
      const match = connections.find(c => c.service === nameEl.textContent.trim());
      if (!match) return;

      const ok = match.status === "connected" || match.status === "running";
      statusEl.style.color = ok ? "var(--success)" : (match.status === "error" ? "var(--danger)" : "var(--warning)");
      const dot = statusEl.querySelector(".status-dot");
      if (dot) dot.style.background = ok ? "var(--success)" : (match.status === "error" ? "var(--danger)" : "var(--warning)");

      const textNode = Array.from(statusEl.childNodes).find(n => n.nodeType === Node.TEXT_NODE && n.textContent.trim());
      const labelText = match.status === "running" ? "Running" : (match.status === "connected" ? "Connected" : (match.status === "error" ? "Error" : "Disconnected"));
      if (textNode) {
        textNode.textContent = "\n                " + labelText + "\n              ";
      }
      if (detailEl && match.detail) {
        detailEl.textContent = match.detail;
      }
    });
  }

  const backend = {
    async bootstrap() {
      const data = await api("/api/bootstrap");
      applyConnectionUI(data.connections);
      return data;
    },

    async saveDraft(handoff) {
      const data = await api("/api/handoffs/draft", {
        method: "POST",
        body: JSON.stringify(handoff)
      });
      await window.RelayUI.refresh();
      return data;
    },

    async publishRevision(handoff) {
      const data = await api("/api/handoffs/publish", {
        method: "POST",
        body: JSON.stringify(handoff)
      });
      await window.RelayUI.refresh();
      return data;
    },

    async checkConnection() {
      const data = await api("/api/connections/check");
      applyConnectionUI(data.connections);
      return data;
    },

    async repairConnections() {
      const data = await api("/api/connections/repair", { method: "POST", body: "{}" });
      applyConnectionUI(data.connections);
      return data;
    },

    async searchSource(handoffId, query) {
      return api(`/api/handoffs/search?handoff_id=${encodeURIComponent(handoffId)}&q=${encodeURIComponent(query)}`);
    },

    async getArtifact(handoffId, ref) {
      return api(`/api/handoffs/artifact?handoff_id=${encodeURIComponent(handoffId)}&ref=${encodeURIComponent(ref)}`);
    },

    async exportData(id = "all") {
      return api(`/api/handoffs/export?id=${encodeURIComponent(id)}`);
    },

    async deleteHandoff(id) {
      const data = await api("/api/handoffs/delete", {
        method: "POST",
        body: JSON.stringify({ id })
      });
      await window.RelayUI.refresh();
      return data;
    },

    async deleteAllData() {
      const data = await api("/api/data/delete-all", { method: "POST", body: "{}" });
      await window.RelayUI.refresh();
      return data;
    },

    async getDiagnostics() {
      return api("/api/diagnostics");
    }
  };

  window.RelayBackend = backend;

  if (window.RelayUI) {
    window.RelayUI.useBackend(backend);
    window.RelayUI.refresh().catch(err => {
      const summary = document.querySelector(".connection-summary span:last-child");
      if (summary) summary.textContent = "Companion unavailable";
      console.error("Relay bootstrap failed:", err);
    });
    setInterval(() => {
      if (document.visibilityState === "visible") {
        window.RelayUI.refresh().catch(() => {});
      }
    }, 2000);
  }
})();
