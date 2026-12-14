package acp

import (
	"context"
	"errors"
	"os"
	"time"
)

type Block map[string]string
type Request struct {
	Model, Effort string
	Prompt        []Block
	Emit          func(string) error
}

type Usage struct {
	Input  int `json:"inputTokens"`
	Output int `json:"outputTokens"`
	Total  int `json:"totalTokens"`
}

type Result struct {
	Response  string
	Usage     *Usage
	Truncated bool
}

type sessionInfo struct {
	SessionID string
	Models    struct {
		AvailableModels []struct{ ModelID string }
	}
	ConfigOptions []struct {
		ID      string
		Options []struct{ Value string }
	}
}

func (worker *workerProcess) configure(session sessionInfo, model string) error {
	for _, item := range session.Models.AvailableModels {
		if item.ModelID == model {
			return worker.call("session/set_model", map[string]string{"sessionId": session.SessionID, "modelId": model}, nil, nil)
		}
	}
	for _, option := range session.ConfigOptions {
		if option.ID != "model" {
			continue
		}
		for _, choice := range option.Options {
			if choice.Value == model {
				return worker.call("session/set_config_option", map[string]string{"sessionId": session.SessionID, "configId": "model", "value": model}, nil, nil)
			}
		}
	}
	return ErrOption
}

// Run owns the lease until the session closes or the process is discarded.
func (worker *workerProcess) Run(ctx context.Context, req Request) (*Result, error) {
	pool := worker.pool
	var err error
	reusable := false
	stop := context.AfterFunc(ctx, func() { pool.release(worker, false) })
	defer func() { pool.release(worker, stop() && reusable) }()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if worker.seq == 0 {
		var init struct{ ProtocolVersion int }
		err = worker.call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}, &init, nil)
		if err != nil || init.ProtocolVersion != 1 {
			return nil, errProtocol
		}
	}
	dir, err := os.MkdirTemp(worker.cmd.Dir, "session-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var session sessionInfo
	err = worker.call("session/new", map[string]any{"cwd": dir, "mcpServers": []any{}}, &session, nil)
	if err != nil {
		return nil, err
	}
	if session.SessionID == "" {
		return nil, errProtocol
	}
	defer func() {
		if ctx.Err() == nil && !errors.Is(err, errProtocol) {
			timer := time.AfterFunc(3*time.Second, func() { pool.release(worker, false) })
			closed := worker.call("session/close", map[string]string{"sessionId": session.SessionID}, nil, nil)
			reusable = timer.Stop() && closed == nil
		}
	}()
	if err = worker.configure(session, req.Model); err != nil {
		return nil, err
	}
	if req.Effort != "" {
		err = worker.call("session/set_config_option", map[string]string{"sessionId": session.SessionID, "configId": "thought_level", "value": req.Effort}, nil, nil)
		if err != nil {
			return nil, err
		}
	}
	turn := turnState{session: session.SessionID, emit: req.Emit}
	params := map[string]any{"sessionId": session.SessionID, "prompt": req.Prompt}
	var response struct {
		StopReason string
		Usage      *Usage
		Meta       struct {
			Antigravity struct{ TurnUsage *Usage }
		} `json:"_meta"`
	}
	err = worker.call("session/prompt", params, &response, &turn)
	if err != nil {
		return nil, err
	}
	if (response.StopReason != "end_turn" && response.StopReason != "max_tokens") || turn.output.Len() == 0 {
		return nil, errors.New("incomplete ACP response")
	}
	content := turn.output.String()
	usage := response.Usage
	if usage == nil {
		usage = response.Meta.Antigravity.TurnUsage
	}
	if usage != nil && usage.Total == 0 {
		usage.Total = usage.Input + usage.Output
	}
	return &Result{Response: content, Usage: usage, Truncated: response.StopReason == "max_tokens"}, nil
}
