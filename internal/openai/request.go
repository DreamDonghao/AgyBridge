package openai

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"agybridge/internal/acp"
	"agybridge/internal/config"
)

const (
	maxRequestBytes = 20 << 20
	maxTextBytes    = 4 << 20
)

type chatRequest struct {
	body   []byte
	images []acp.Block

	StreamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
	Model      string           `json:"model"`
	Messages   []chatMessage    `json:"messages"`
	Stream     bool             `json:"stream"`
	Effort     string           `json:"reasoning_effort"`
	Tools      []toolDefinition `json:"tools"`
	ToolChoice json.RawMessage  `json:"tool_choice"`
	Parallel   *bool            `json:"parallel_tool_calls"`
	Format     *responseFormat  `json:"response_format"`
}

func readChatRequest(writer *record, request *http.Request, cfg config.Settings) *chatRequest {
	mediaType, _, _ := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		Fail(writer, 415, "Expected application/json")
		return nil
	}
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, maxRequestBytes))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			Fail(writer, 413, "Request body exceeds 20 MiB")
		} else {
			Fail(writer, 400, "Cannot read request body")
		}
		return nil
	}
	var params chatRequest
	params.Model = cfg.Model
	params.Effort = cfg.Effort
	if json.Unmarshal(body, &params) != nil || !config.ModelID.MatchString(params.Model) || len(params.Messages) == 0 {
		Fail(writer, 400, "Expected valid JSON with model and nonempty messages")
		return nil
	}
	body, images, err := extractImages(body, params.Messages)
	if err != nil {
		invalid(writer, "messages", err.Error())
		return nil
	}
	if len(body) > maxTextBytes {
		Fail(writer, 413, "Request without images exceeds 4 MiB")
		return nil
	}
	if err := validateMessages(params.Messages); err != nil {
		invalid(writer, "messages", err.Error())
		return nil
	}

	if !config.ValidEffort(params.Effort) {
		invalid(writer, "reasoning_effort", "reasoning_effort must be none, low, medium, high, xhigh or max")
		return nil
	}

	params.body, params.images = body, images
	return &params
}
