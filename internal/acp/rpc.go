package acp

import (
	"encoding/json"
	"errors"
	"strings"
)

type turnState struct {
	emit    func(string) error
	session string
	output  strings.Builder
}

var errProtocol = errors.New("AGY ACP communication failed")

// ErrOption indicates that AGY cannot use the requested model or effort.
var ErrOption = errors.New("unsupported ACP model or thinking level")

func (worker *workerProcess) call(method string, params any, result any, turn *turnState) error {
	worker.seq++
	enc := json.NewEncoder(worker.in)
	if enc.Encode(map[string]any{"jsonrpc": "2.0", "id": worker.seq, "method": method, "params": params}) != nil {
		return errProtocol
	}
	for worker.lines.Scan() {
		var msg struct {
			ID     json.RawMessage
			Method string
			Result json.RawMessage
			Error  *struct{ Code int }
			Params struct {
				SessionID string
				Update    struct {
					SessionUpdate string
					Content       struct{ Type, Text string }
				}
			}
		}
		if json.Unmarshal(worker.lines.Bytes(), &msg) != nil {
			return errProtocol
		}
		if msg.Method != "" {
			if msg.ID != nil {
				reply := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
				if msg.Method == "session/request_permission" {
					reply["result"] = map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}
				} else {
					reply["error"] = map[string]any{"code": -32601, "message": "Unsupported client method"}
				}
				if enc.Encode(reply) != nil {
					return errProtocol
				}
			}
			update := msg.Params.Update
			if turn != nil && msg.Method == "session/update" && msg.Params.SessionID == turn.session && update.SessionUpdate == "agent_message_chunk" && update.Content.Type == "text" {
				if turn.output.Len()+len(update.Content.Text) > 16<<20 {
					return errProtocol
				}
				turn.output.WriteString(update.Content.Text)
				if turn.emit != nil && update.Content.Text != "" {
					if err := turn.emit(update.Content.Text); err != nil {
						return errProtocol
					}
				}
			}
			continue
		}
		var id int
		if json.Unmarshal(msg.ID, &id) != nil || id != worker.seq {
			return errProtocol
		}
		if msg.Error != nil {
			if msg.Error.Code == -32602 && (method == "session/set_config_option" || method == "session/set_model") {
				return ErrOption
			}
			return errors.New("AGY rejected " + method)
		}
		if msg.Result == nil || result != nil && json.Unmarshal(msg.Result, result) != nil {
			return errProtocol
		}
		return nil
	}
	return errProtocol
}
