package nativehost

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/relay/companion/internal/config"
	"github.com/relay/companion/internal/logging"
	"github.com/relay/companion/internal/models"
	"github.com/relay/companion/internal/store"
)

const MaxMessageBytes = 1024 * 1024 // 1 MiB Chrome Native Messaging limit

type Request struct {
	ProtocolVersion string          `json:"protocol_version"`
	Action          string          `json:"action"`
	RequestID       string          `json:"request_id,omitempty"`
	Payload         json.RawMessage `json:"payload,omitempty"`
}

type Response struct {
	ProtocolVersion string `json:"protocol_version"`
	RequestID       string `json:"request_id,omitempty"`
	OK              bool   `json:"ok"`
	Error           string `json:"error,omitempty"`
	Data            any    `json:"data,omitempty"`
}

func Serve(r io.Reader, w io.Writer, st *store.Store, lg *logging.Logger) error {
	paths, _ := config.ResolvePaths()
	return ServeWithPaths(r, w, st, lg, paths)
}

func ServeWithPaths(r io.Reader, w io.Writer, st *store.Store, lg *logging.Logger, paths config.Paths) error {
	for {
		var lenBuf [4]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		length := binary.LittleEndian.Uint32(lenBuf[:])
		if length == 0 || length > MaxMessageBytes {
			_ = writeMsg(w, Response{
				ProtocolVersion: config.ProtocolVersion,
				OK:              false,
				Error:           fmt.Sprintf("invalid message length: %d", length),
			})
			return errors.New("message size out of bounds")
		}

		buf := make([]byte, length)
		if _, err := io.ReadFull(r, buf); err != nil {
			return err
		}

		var req Request
		if err := json.Unmarshal(buf, &req); err != nil {
			_ = writeMsg(w, Response{
				ProtocolVersion: config.ProtocolVersion,
				OK:              false,
				Error:           "invalid JSON payload",
			})
			continue
		}

		resp := handle(req, st, lg, paths)
		if err := writeMsg(w, resp); err != nil {
			return err
		}
	}
}

func handle(req Request, st *store.Store, lg *logging.Logger, paths config.Paths) Response {
	if req.ProtocolVersion != config.ProtocolVersion {
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              false,
			Error:           "unsupported protocol_version: " + req.ProtocolVersion,
		}
	}

	settings, _ := config.LoadSettings(paths)

	switch req.Action {
	case "ping":
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              true,
			Data: map[string]any{
				"status":  "running",
				"version": "2.0.0",
				"paused":  settings.Paused,
			},
		}
	case "get_status":
		handoffs, _ := st.ListHandoffs()
		activity, _ := st.ListActivity(10)
		retCtx, _ := st.GetReturnContext("")
		agState := "Idle"
		if retCtx != nil && retCtx.HasUpdate && retCtx.BuildState != "" {
			agState = retCtx.BuildState
		}
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              true,
			Data: map[string]any{
				"status":            "running",
				"version":           "2.0.0",
				"paused":            settings.Paused,
				"retention_days":    settings.RetentionDays,
				"handoff_count":     len(handoffs),
				"antigravity_state": agState,
				"activity":          activity,
			},
		}
	case "get_return_context":
		var body struct {
			ConversationID string `json:"conversation_id"`
		}
		if len(req.Payload) > 0 {
			_ = json.Unmarshal(req.Payload, &body)
		}
		retCtx, err := st.GetReturnContext(body.ConversationID)
		if err != nil {
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              false,
				Error:           err.Error(),
			}
		}
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              true,
			Data:            retCtx,
		}
	case "set_paused":
		var body struct {
			Paused bool `json:"paused"`
		}
		if err := json.Unmarshal(req.Payload, &body); err != nil {
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              false,
				Error:           "invalid payload: " + err.Error(),
			}
		}
		settings.Paused = body.Paused
		if err := config.SaveSettings(paths, settings); err != nil {
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              false,
				Error:           err.Error(),
			}
		}
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              true,
			Data:            map[string]any{"paused": settings.Paused},
		}
	case "capture_handoff", "capture_delta":
		if settings.Paused {
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              true,
				Data:            map[string]any{"skipped": true, "reason": "Relay capture is paused"},
			}
		}
		var input models.CaptureInput
		if err := json.Unmarshal(req.Payload, &input); err != nil {
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              false,
				Error:           "invalid capture payload: " + err.Error(),
			}
		}
		for _, pat := range settings.PrivacyExcludePatterns {
			p := strings.ToLower(strings.TrimSpace(pat))
			if p != "" && (strings.Contains(strings.ToLower(input.Title), p) || strings.Contains(strings.ToLower(input.ConversationURL), p)) {
				return Response{
					ProtocolVersion: config.ProtocolVersion,
					RequestID:       req.RequestID,
					OK:              true,
					Data:            map[string]any{"skipped": true, "reason": "excluded by privacy pattern"},
				}
			}
		}
		h, err := st.RecordCapture(input)
		if err != nil {
			lg.Error("nativehost", req.Action, req.RequestID, "CAPTURE_ERR", err.Error())
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              false,
				Error:           err.Error(),
			}
		}
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              true,
			Data: map[string]any{
				"handoff_id":      h.ID,
				"revision":        h.Revision,
				"acked_revision":  h.AckedRevision,
				"coverage_status": h.CoverageStatus,
				"workspace":       h.Workspace,
			},
		}
	case "list_handoffs":
		list, err := st.ListHandoffs()
		if err != nil {
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              false,
				Error:           err.Error(),
			}
		}
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              true,
			Data:            map[string]any{"handoffs": list},
		}
	default:
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              false,
			Error:           "unknown action: " + req.Action,
		}
	}
}

func writeMsg(w io.Writer, resp Response) error {
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(b)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
