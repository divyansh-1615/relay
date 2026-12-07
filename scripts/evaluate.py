import json
import os
import statistics
import subprocess
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
BIN = ROOT / "dist" / "relay-companion"


def main():
    with tempfile.TemporaryDirectory() as tmp:
        env = os.environ.copy()
        env["RELAY_DATA_DIR"] = tmp
        env["RELAY_DISABLE_KEYRING"] = "1"

        # Seed a realistic 20-message synthetic conversation via native-host
        msgs = []
        for i in range(1, 21):
            role = "user" if i % 2 == 1 else "assistant"
            text = (
                f"Turn {i}: We ruled out Redis Cluster for phase 1. "
                f"We will use Postgres 16 for durable metadata and SQLite WAL for local cache. "
                f"Constraint: Python 3.12 only. Acceptance: ingestion resumes without duplicating jobs."
            )
            if i == 10:
                text += "\n```python\ndef checkpoint(job_id: str) -> bool:\n    return True\n```"
            msgs.append({"id": f"m{i}", "ordinal": i, "role": role, "text": text})

        raw_chars = sum(len(m["text"]) for m in msgs)
        raw_tokens_est = (raw_chars + 3) // 4

        payload = {
            "conversation_id": "eval_conv_1",
            "title": "Eval-Pipeline",
            "workspace": "eval-pipeline",
            "coverage": "COMPLETE",
            "coverage_reason": "All 20 synthetic turns loaded.",
            "loaded_count": 20,
            "duration_ms": 15,
            "adapter_version": "gemini-dom-1.0",
            "messages": msgs,
            "artifacts": [],
        }

        import struct
        req = json.dumps({"protocol_version": "1.0", "action": "capture_handoff", "request_id": "eval-1", "payload": payload}).encode()
        res_raw = subprocess.run([str(BIN), "native-host"], input=struct.pack("<I", len(req)) + req, capture_output=True, env=env, check=True).stdout
        resp_len = struct.unpack("<I", res_raw[:4])[0]
        handoff = json.loads(res_raw[4:4 + resp_len])["data"]["handoff"]
        hid = handoff["id"]

        # Publish revision 1 via MCP? Publish via HTTP or Go store: let's measure MCP list + search latency
        latencies = []
        for _ in range(10):
            t0 = time.perf_counter()
            mcp_in = (
                json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "relay_list_handoffs", "arguments": {}}}) + "\n" +
                json.dumps({"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "relay_search_evidence", "arguments": {"handoff_id": hid, "query": "Postgres 16"}}}) + "\n"
            )
            out = subprocess.run([str(BIN), "mcp"], input=mcp_in.encode(), capture_output=True, env=env, check=True).stdout
            latencies.append((time.perf_counter() - t0) * 1000)

        p95 = sorted(latencies)[int(len(latencies) * 0.95) - 1]
        print(json.dumps({
            "synthetic_turns": 20,
            "raw_transcript_est_tokens": raw_tokens_est,
            "mcp_roundtrip_p95_ms": round(p95, 2),
            "note": "Includes cold process spawn overhead for stdio MCP."
        }, indent=2))


if __name__ == "__main__":
    main()
