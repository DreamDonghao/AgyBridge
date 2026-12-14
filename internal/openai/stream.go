package openai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type streamReply struct {
	writer                *record
	id, model             string
	created               int64
	includeUsage, started bool
}

func (stream *streamReply) event(data string) error {
	ctrl := http.NewResponseController(stream.writer.ResponseWriter)
	_ = ctrl.SetWriteDeadline(time.Now().Add(30 * time.Second))
	defer ctrl.SetWriteDeadline(time.Time{})
	if _, err := fmt.Fprintf(stream.writer, "data: %s\n\n", data); err != nil {
		return err
	}
	return ctrl.Flush()
}

func (stream *streamReply) chunk(delta map[string]any, reason any, usage any) error {
	choices := []any{}
	if delta != nil {
		choices = append(choices, map[string]any{"index": 0, "delta": delta, "finish_reason": reason})
	}
	data := map[string]any{"id": stream.id, "object": "chat.completion.chunk", "created": stream.created, "model": stream.model, "choices": choices}
	if stream.includeUsage {
		data["usage"] = usage
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return stream.event(string(encoded))
}

func (stream *streamReply) begin() error {
	if stream.started {
		return nil
	}
	stream.started = true
	headers := stream.writer.Header()
	headers.Set("Content-Type", "text/event-stream; charset=utf-8")
	headers.Set("Cache-Control", "no-cache, no-transform")
	headers.Set("X-Accel-Buffering", "no")
	return stream.chunk(map[string]any{"role": "assistant", "content": ""}, nil, nil)
}

func (stream *streamReply) text(value string) error {
	if err := stream.begin(); err != nil {
		return err
	}
	return stream.chunk(map[string]any{"content": value}, nil, nil)
}

func (stream *streamReply) finish(message map[string]any, reason string, usage any) error {
	if !stream.started {
		if err := stream.begin(); err != nil {
			return err
		}
		delete(message, "role")
		if calls, ok := message["tool_calls"].([]any); ok {
			delete(message, "content")
			for index, call := range calls {
				call.(map[string]any)["index"] = index
			}
		}
		if err := stream.chunk(message, nil, nil); err != nil {
			return err
		}
	}
	if err := stream.chunk(map[string]any{}, reason, nil); err != nil {
		return err
	}
	if stream.includeUsage {
		if err := stream.chunk(nil, nil, usage); err != nil {
			return err
		}
	}
	return stream.event("[DONE]")
}

func (stream *streamReply) failure(status int, message string) {
	if !stream.started {
		Fail(stream.writer, status, message)
		return
	}
	stream.writer.Status = status
	stream.writer.Error = message
	data, _ := json.Marshal(map[string]any{"error": map[string]string{"message": message, "type": "server_error"}})
	stream.event(string(data))
	stream.event("[DONE]")
}
