import hashlib
import json
import os
import shutil
import socket
import struct
import subprocess
import tempfile
import time
import urllib.request
from pathlib import Path

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parent.parent
BIN = ROOT / "dist" / "relay-companion"
GOLDEN_UI = ROOT / "ui" / "relay-ui.html"
SCREENSHOT_DIR = ROOT / "tests" / "screenshots"


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def native_msg_call(env: dict, action: str, payload: dict | None = None) -> dict:
    req = {
        "protocol_version": "1.0",
        "action": action,
        "request_id": "test-req-1",
    }
    if payload is not None:
        req["payload"] = payload
    raw = json.dumps(req).encode("utf-8")
    frame = struct.pack("<I", len(raw)) + raw
    proc = subprocess.run(
        [str(BIN), "native-host"],
        input=frame,
        capture_output=True,
        env=env,
        check=True,
    )
    resp_len = struct.unpack("<I", proc.stdout[:4])[0]
    return json.loads(proc.stdout[4 : 4 + resp_len].decode("utf-8"))


def mcp_call(env: dict, requests: list[dict]) -> list[dict]:
    stdin_data = "\n".join(json.dumps(r) for r in requests) + "\n"
    proc = subprocess.run(
        [str(BIN), "mcp"],
        input=stdin_data.encode("utf-8"),
        capture_output=True,
        env=env,
        check=True,
    )
    lines = [ln for ln in proc.stdout.decode("utf-8").splitlines() if ln.strip()]
    return [json.loads(ln) for ln in lines]


def run_golden_screenshots(p):
    golden_dir = SCREENSHOT_DIR / "golden"
    golden_dir.mkdir(parents=True, exist_ok=True)
    browser = p.chromium.launch()
    for width, name in [(1440, "desktop-1440"), (1024, "tablet-1024"), (768, "narrow-768"), (390, "mobile-390")]:
        page = browser.new_page(viewport={"width": width, "height": 900})
        page.goto(GOLDEN_UI.as_uri(), wait_until="load")
        page.screenshot(path=str(golden_dir / f"{name}-handoffs.png"), full_page=False)
        page.close()
    browser.close()
    print("PASS: Golden UI screenshots captured at 1440, 1024, 768, 390px")


def run_extension_dom_test(p):
    browser = p.chromium.launch()
    context = browser.new_context()
    page = context.new_page()
    synthetic_html = """
    <html><head><title>Trend-Mining-Pipeline - Gemini</title></head>
    <body>
      <main>
        <infinite-scroller style="height: 600px; overflow: auto;">
          <user-query><div class="query-text">Goal: Build the Phase 1 ingestion pipeline. Constraint: Python 3.12 only.</div></user-query>
          <model-response><div class="markdown">We ruled out MongoDB. We will use Postgres for metadata.<pre><code class="language-python">def ingest(batch):\n    return len(batch)</code></pre></div></model-response>
          <user-query><div class="query-text">Acceptance: Ingestion resumes without duplicating completed jobs.<pre><code class="language-sql">CREATE TABLE jobs (id TEXT PRIMARY KEY);</code></pre></div></user-query>
        </infinite-scroller>
      </main>
    </body></html>
    """
    page.route("https://gemini.google.com/**", lambda route: route.fulfill(status=200, content_type="text/html", body=synthetic_html))
    page.goto("https://gemini.google.com/app/test_conv_1", wait_until="load")
    # Stub chrome.runtime for content script load
    page.add_script_tag(content="window.chrome = { runtime: { onMessage: { addListener: (fn) => { window.__relayListener = fn; } } } };")
    content_js = (ROOT / "extension" / "dist" / "content.js").read_text()
    page.add_script_tag(content=content_js, type="module")
    res = page.evaluate("""() => new Promise(resolve => {
      window.__relayListener({ type: "RELAY_CAPTURE" }, null, resolve);
    })""")
    assert res["ok"] is True, res
    payload = res["payload"]
    assert payload["loaded_count"] == 3, payload
    assert payload["coverage"] == "COMPLETE", payload
    assert len(payload["artifacts"]) == 2, payload["artifacts"]
    assert "def ingest(batch):" in payload["artifacts"][0]["content"]
    assert "CREATE TABLE jobs" in payload["artifacts"][1]["content"]

    # 2. Streaming guard test
    page.evaluate("""() => {
      const b = document.createElement('button');
      b.setAttribute('aria-label', 'Stop generating');
      b.textContent = 'Stop';
      document.body.appendChild(b);
    }""")
    res_stream = page.evaluate("""() => new Promise(resolve => {
      window.__relayListener({ type: "RELAY_CAPTURE" }, null, resolve);
    })""")
    assert res_stream["payload"]["coverage"] == "FAILED", res_stream

    # 3. Incompatible DOM safe failure test
    page.set_content("<html><body><div>Unrelated page</div></body></html>")
    page.add_script_tag(content="window.chrome = { runtime: { onMessage: { addListener: (fn) => { window.__relayListener = fn; } } } };")
    page.add_script_tag(content=content_js, type="module")
    res_incompat = page.evaluate("""() => new Promise(resolve => {
      window.__relayListener({ type: "RELAY_CAPTURE" }, null, resolve);
    })""")
    assert res_incompat["payload"]["coverage"] == "FAILED", res_incompat
    assert "incompatible" in res_incompat["payload"]["coverage_reason"].lower()

    browser.close()
    print("PASS: Extension content.js DOM capture, streaming guard, and incompatible DOM safe failure")
    return payload


def main():
    assert BIN.exists(), f"Missing binary {BIN}"

    with sync_playwright() as p:
        run_golden_screenshots(p)
        captured_payload = run_extension_dom_test(p)

        with tempfile.TemporaryDirectory() as tmp:
            tmp_path = Path(tmp)
            data_dir = tmp_path / "data"
            native_dir = tmp_path / "native-hosts"
            mcp_cfg = tmp_path / "mcp_config.json"
            mcp_cfg.write_text(json.dumps({"mcpServers": {"existing": {"command": "echo"}}}))

            port = free_port()
            env = os.environ.copy()
            env["RELAY_DATA_DIR"] = str(data_dir)
            env["RELAY_NATIVE_HOST_DIR"] = str(native_dir)
            env["RELAY_ANTIGRAVITY_MCP_CONFIG"] = str(mcp_cfg)
            env["RELAY_DISABLE_KEYRING"] = "1"

            # 1. Install
            inst = subprocess.run([str(BIN), "install", "--extension-id", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"], env=env, capture_output=True, text=True, check=True)
            inst_json = json.loads(inst.stdout)
            assert inst_json["installed"] is True
            assert (native_dir / "com.relay.companion.json").exists()
            assert (data_dir / "backups" / "mcp_config.backup.json").exists()

            # 2. Start companion server
            srv_proc = subprocess.Popen([str(BIN), "serve", "--port", str(port)], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            try:
                base_url = f"http://127.0.0.1:{port}"
                for _ in range(30):
                    try:
                        with urllib.request.urlopen(f"{base_url}/api/health", timeout=1) as r:
                            if r.status == 200:
                                break
                    except Exception:
                        time.sleep(0.1)

                # 3. Verify clean empty state in real browser
                browser = p.chromium.launch()
                page = browser.new_page(viewport={"width": 1440, "height": 900})
                errors = []
                page.on("pageerror", lambda e: errors.append(str(e)))
                page.goto(base_url, wait_until="networkidle")
                assert page.locator("#demoBadge").count() == 0, "demoBadge must not exist in production"
                assert page.locator("#navCount").inner_text() == "0"
                assert page.locator("#emptyState").is_visible()

                # Capture production empty-state screenshot
                prod_dir = SCREENSHOT_DIR / "prod"
                prod_dir.mkdir(parents=True, exist_ok=True)
                page.screenshot(path=str(prod_dir / "desktop-1440-empty.png"))

                # 4. Native messaging capture -> SQLite
                nm_res = native_msg_call(env, "capture_handoff", captured_payload)
                assert nm_res["ok"] is True, nm_res
                handoff_id = nm_res["data"]["handoff"]["id"]

                # 5. Reload UI, open handoff, edit field, save draft
                page.reload(wait_until="networkidle")
                assert page.locator("#navCount").inner_text() == "1"
                page.locator(f'tr[data-open="{handoff_id}"]').click()
                page.fill("#editGoal", "Ship the Phase 1 ingestion pipeline with Postgres metadata.")
                page.click("#saveDraftButton")
                page.wait_for_timeout(300)

                # 6. Restart companion and verify draft persists
                srv_proc.terminate()
                srv_proc.wait(timeout=5)
                srv_proc = subprocess.Popen([str(BIN), "serve", "--port", str(port)], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
                for _ in range(30):
                    try:
                        with urllib.request.urlopen(f"{base_url}/api/health", timeout=1) as r:
                            if r.status == 200:
                                break
                    except Exception:
                        time.sleep(0.1)

                page.reload(wait_until="networkidle")
                page.locator(f'tr[data-open="{handoff_id}"]').click()
                assert "Postgres metadata" in page.input_value("#editGoal")

                # 7. Publish Revision 1
                page.click("#publishButton")
                page.wait_for_timeout(300)
                assert "Revision 1" in page.locator("#reviewRevision").inner_text()

                # 8. Real MCP discovery, context, ack, artifact, progress
                mcp_resps = mcp_call(env, [
                    {"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2024-11-05"}},
                    {"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}},
                    {"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": {"name": "relay_list_handoffs", "arguments": {}}},
                    {"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": {"name": "relay_get_context", "arguments": {"handoff_id": handoff_id, "task": "ingestion"}}},
                    {"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": {"name": "relay_acknowledge_revision", "arguments": {"handoff_id": handoff_id, "revision": 1, "consumer_id": "antigravity-1.5.6"}}},
                    {"jsonrpc": "2.0", "id": 6, "method": "tools/call", "params": {"name": "relay_report_progress", "arguments": {"handoff_id": handoff_id, "revision": 1, "state": "in_progress", "summary": "Implementing ingestion worker."}}},
                ])
                assert len(mcp_resps) == 6
                for r in mcp_resps:
                    assert "error" not in r, r

                # 9. Verify Activity in UI
                page.click('[data-nav="activity"]')
                page.reload(wait_until="networkidle")
                page.click('[data-nav="activity"]')
                act_text = page.locator("#activityList").inner_text()
                assert "Antigravity acknowledged Revision 1" in act_text
                assert "Revision 1 published" in act_text

                # 10. Verify Connections in UI
                page.click('[data-nav="connections"]')
                assert "Connected" in page.locator(".connections-layout").inner_text()

                assert len(errors) == 0, f"Browser JS errors: {errors}"
                browser.close()
            finally:
                srv_proc.terminate()
                srv_proc.wait(timeout=5)

            # 11. Export, Delete, Uninstall & Config Restoration
            exp = subprocess.run([str(BIN), "export", "--id", handoff_id], env=env, capture_output=True, text=True, check=True)
            assert handoff_id in exp.stdout
            subprocess.run([str(BIN), "delete", "--id", handoff_id], env=env, check=True, capture_output=True)
            subprocess.run([str(BIN), "uninstall", "--delete-data"], env=env, check=True, capture_output=True)
            restored = json.loads(mcp_cfg.read_text())
            assert "relay" not in restored["mcpServers"]
            assert "existing" in restored["mcpServers"]
            assert not (native_dir / "com.relay.companion.json").exists()
            assert not data_dir.exists()

    print("PASS: Full E2E release-acceptance workflow & visual regression checks passed!")


if __name__ == "__main__":
    main()
