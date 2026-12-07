export const PROTOCOL_VERSION = "1.0";
export const ADAPTER_VERSION = "gemini-dom-1.0";

export type CoverageStatus = "COMPLETE" | "PARTIAL" | "UNKNOWN" | "FAILED";

export interface CapturedMessage {
  id: string;
  ordinal: number;
  role: "user" | "assistant";
  text: string;
  fingerprint: string;
  captured_at: string;
}

export interface CapturedArtifact {
  id: string;
  name: string;
  language: string;
  media_type: string;
  hash: string;
  content: string;
  source_msg_id: string;
  captured_at: string;
}

export interface CapturePayload {
  conversation_id: string;
  conversation_url: string;
  title: string;
  workspace: string;
  coverage: CoverageStatus;
  coverage_reason: string;
  loaded_count: number;
  estimated_total?: number;
  duration_ms: number;
  adapter_version: string;
  messages: CapturedMessage[];
  artifacts: CapturedArtifact[];
}

export interface NativeRequest {
  protocol_version: string;
  action: "ping" | "capture_handoff" | "list_handoffs";
  request_id: string;
  payload?: unknown;
}

export interface NativeResponse {
  protocol_version: string;
  request_id?: string;
  ok: boolean;
  error?: string;
  data?: unknown;
}
