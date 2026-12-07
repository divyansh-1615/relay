package nativehost

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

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

		resp := handle(req, st, lg)
		if err := writeMsg(w, resp); err != nil {
			return err
		}
	}
}

func handle(req Request, st *store.Store, lg *logging.Logger) Response {
	if req.ProtocolVersion != config.ProtocolVersion {
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              false,
			Error:           "unsupported protocol_version: " + req.ProtocolVersion,
		}
	}

	switch req.Action {
	case "ping":
		return Response{
			ProtocolVersion: config.ProtocolVersion,
			RequestID:       req.RequestID,
			OK:              true,
			Data:            map[string]any{"status": "running", "version": "1.0.0"},
		}
	case "capture_handoff":
		var input models.CaptureInput
		if err := json.Unmarshal(req.Payload, &input); err != nil {
			return Response{
				ProtocolVersion: config.ProtocolVersion,
				RequestID:       req.RequestID,
				OK:              false,
				Error:           "invalid capture payload: " + err.Error(),
			}
		}
		h, err := st.RecordCapture(input)
		if err != nil {
			lg.Error("nativehost", "capture_handoff", req.RequestID, "CAPTURE_ERR", err.Error())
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
			Data:            map[string]any{"handoff": h},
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
