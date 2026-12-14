package openai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"agybridge/internal/acp"
)

func (app *Service) tryStart() bool {
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.active >= app.store.Current().Settings.Concurrency {
		return false
	}
	app.active++
	return true
}

func (app *Service) finishRequest() {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.active--
}

func (app *Service) chat(writer *record, request *http.Request) {
	cfg := app.store.Current().Settings
	params := readChatRequest(writer, request, cfg)
	if params == nil {
		return
	}
	model := params.Model
	if target := cfg.Aliases[model]; target != "" {
		model = target
	}
	writer.Model = model
	if !app.tryStart() {
		writer.Header().Set("Retry-After", "2")
		Fail(writer, 429, "Concurrent request limit reached")
		return
	}
	defer app.finishRequest()
	ctx, cancel := context.WithTimeout(request.Context(), time.Duration(cfg.Timeout)*time.Second)
	defer cancel()
	policy, err := prepareTools(params.Tools, params.ToolChoice)
	if err != nil {
		param := "tools"
		if strings.Contains(err.Error(), "tool_choice") {
			param = "tool_choice"
		}
		invalid(writer, param, err.Error())
		return
	}
	policy.single = params.Parallel != nil && !*params.Parallel
	err = policy.configureOutput(params.Format)
	if err != nil {
		invalid(writer, "response_format", err.Error())
		return
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		Fail(writer, 500, "Cannot create response ID")
		return
	}
	callID := hex.EncodeToString(id[:])
	stream := streamReply{writer: writer, id: "chatcmpl-" + callID, created: time.Now().Unix(), model: params.Model, includeUsage: params.StreamOptions.IncludeUsage}
	var emit func(string) error
	// A validated response may need a retry. Only plain text can be emitted immediately.
	if params.Stream && len(policy.schemas) == 0 && policy.output == nil {
		emit = stream.text
	}
	answer, message, finishReason, err := policy.complete(ctx, "call_"+callID, func(prompt string) (*acp.Result, error) {
		return app.ask(ctx, model, params.Effort, params.body, prompt, params.images, emit)
	})
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		stream.failure(504, "AGY timed out")
		return
	}
	if errors.Is(err, acp.ErrOption) {
		Fail(writer, 400, err.Error())
		return
	}
	if err != nil {
		stream.failure(502, err.Error())
		return
	}
	stream.respond(params.Stream, answer, message, finishReason)
}

func (stream *streamReply) respond(streaming bool, answer *acp.Result, message map[string]any, finishReason string) {
	writer := stream.writer
	if answer.Truncated {
		finishReason = "length"
	}
	completion := map[string]any{
		"id": stream.id, "object": "chat.completion",
		"created": time.Now().Unix(), "model": stream.model,
		"choices": []any{map[string]any{
			"index": 0, "finish_reason": finishReason, "message": message,
		}},
	}
	if usage := answer.Usage; usage != nil {
		writer.Tokens = usage.Total
		completion["usage"] = map[string]int{"prompt_tokens": usage.Input, "completion_tokens": usage.Output, "total_tokens": usage.Total}
	}
	if streaming {
		if err := stream.finish(message, finishReason, completion["usage"]); err != nil {
			writer.Status = 502
			writer.Error = "stream write failed"
		}
		return
	}
	json.NewEncoder(writer).Encode(completion)
}
