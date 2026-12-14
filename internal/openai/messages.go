package openai

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type chatMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"tool_call_id"`
	ToolCalls  []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string  `json:"name"`
			Arguments *string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func textContent(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return false
	}
	if raw[0] == '"' {
		return true
	}
	var parts []struct {
		Type string  `json:"type"`
		Text *string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil || len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		if part.Type != "text" || part.Text == nil {
			return false
		}
	}
	return true
}

func validateMessages(messages []chatMessage) error {
	pending := make(map[string]bool)
	seen := make(map[string]bool)
	for index, message := range messages {
		if message.Role != "tool" && len(pending) > 0 {
			return fmt.Errorf("missing tool results before messages[%d]", index)
		}
		if message.Role != "tool" && message.ToolCallID != "" {
			return errors.New("tool_call_id is only valid for tool messages")
		}
		if message.Role != "assistant" && len(message.ToolCalls) > 0 {
			return errors.New("only assistant messages can contain tool_calls")
		}
		switch message.Role {
		case "tool":
			if !pending[message.ToolCallID] {
				return fmt.Errorf("unmatched or duplicate tool_call_id at messages[%d]", index)
			}
			delete(pending, message.ToolCallID)
		case "assistant":
			for _, call := range message.ToolCalls {
				if strings.TrimSpace(call.ID) == "" || seen[call.ID] || call.Type != "function" ||
					!functionName.MatchString(call.Function.Name) || call.Function.Arguments == nil {
					return fmt.Errorf("invalid or duplicate function call at messages[%d]", index)
				}
				seen[call.ID], pending[call.ID] = true, true
			}
			if len(message.ToolCalls) > 0 && (len(message.Content) == 0 || string(message.Content) == "null") {
				continue
			}
		case "system", "developer", "user":
		default:
			return fmt.Errorf("unsupported role at messages[%d]", index)
		}
		if !textContent(message.Content) {
			return fmt.Errorf("messages[%d].content must be a string or a nonempty array of text parts", index)
		}
	}
	if len(pending) > 0 {
		return errors.New("missing tool results for assistant tool_calls")
	}
	return nil
}
