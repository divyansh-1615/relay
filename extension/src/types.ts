export const PROTOCOL_VERSION = "1.0";
export const ADAPTER_VERSION = "gemini-dom-2.0";
export const MAX_QUEUE_ITEMS = 100;
export const MAX_MESSAGE_BYTES = 900 * 1024;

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
  delta_id?: string;
  is_delta?: boolean;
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

export interface QueuedDelta {
  id: string;
  payload: CapturePayload;
  attempts: number;
  next_retry_at: number;
  created_at: number;
}

export interface NativeRequest {
  protocol_version: string;
  action: "ping" | "capture_handoff" | "capture_delta" | "list_handoffs" | "get_status" | "set_paused" | "get_return_context";
  request_id: string;
  payload?: unknown;
}

export interface ReturnContext {
  has_update: boolean;
  handoff_id?: string;
  conversation_id?: string;
  workspace?: string;
  head_revision: number;
  acked_revision: number;
  build_state?: string;
  latest_progress?: {
    state: string;
    summary: string;
    implemented?: string[];
    tests_run?: string[];
    deviations?: string[];
    questions?: string[];
    reported_at?: string;
  };
  brief_markdown?: string;
  brief_digest?: string;
}

export interface NativeResponse {
  protocol_version: string;
  request_id?: string;
  ok: boolean;
  error?: string;
  data?: unknown;
}
