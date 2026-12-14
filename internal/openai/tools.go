package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"agybridge/internal/acp"
)

const toolInstructions = `Return one JSON object without Markdown fences. Choose one form:
{"tool_calls":[{"name":"function_name","arguments":{}}]}
{"content":"final answer"}
Use only functions declared in tools, with argument objects matching their parameter schemas. Exclude built-in web operations from tool_calls. If tool_choice is required, return at least one call.
`

type toolDefinition struct {
	Type     string `json:"type"`
	Function struct {
		Name       string          `json:"name"`
		Parameters json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type toolReply struct {
	Content   *string `json:"content"`
	ToolCalls []struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"tool_calls"`
}

type toolPolicy struct {
	schemas  map[string]*jsonschema.Schema
	required bool
	forced   string
	single   bool
	output   *jsonschema.Schema
}

var functionName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func compileParameters(raw json.RawMessage) (*jsonschema.Schema, error) {
	if len(raw) == 0 {
		raw = json.RawMessage(`{"type":"object","maxProperties":0}`)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if _, ok := doc.(map[string]any); !ok {
		return nil, errors.New("parameters must be an object")
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	const location = "https://agybridge.invalid/parameters.json"
	if err := compiler.AddResource(location, doc); err != nil {
		return nil, err
	}
	return compiler.Compile(location)
}

func prepareTools(tools []toolDefinition, choice json.RawMessage) (toolPolicy, error) {
	policy := toolPolicy{schemas: make(map[string]*jsonschema.Schema)}
	for _, tool := range tools {
		name := tool.Function.Name
		if tool.Type != "function" || !functionName.MatchString(name) || policy.schemas[name] != nil {
			return policy, errors.New("expected unique function tools with valid names")
		}
		schema, err := compileParameters(tool.Function.Parameters)
		if err != nil {
			return policy, errors.New("invalid parameters schema or external reference for " + name)
		}
		policy.schemas[name] = schema
	}
	var mode string
	switch {
	case len(choice) == 0 || string(choice) == "null":
	case json.Unmarshal(choice, &mode) == nil:
		switch mode {
		case "none":
			policy.schemas = nil
		case "auto":
		case "required":
			policy.required = true
		default:
			return policy, errors.New("invalid tool_choice")
		}
	default:
		var selected toolDefinition
		if json.Unmarshal(choice, &selected) != nil || selected.Type != "function" || policy.schemas[selected.Function.Name] == nil {
			return policy, errors.New("tool_choice must select a declared function")
		}
		policy.forced = selected.Function.Name
		policy.required = true
	}
	if policy.required && len(policy.schemas) == 0 {
		return policy, errors.New("tool_choice requires at least one tool")
	}
	return policy, nil
}

func (policy toolPolicy) complete(ctx context.Context, id string, run func(string) (*acp.Result, error)) (*acp.Result, map[string]any, string, error) {
	prompt := textInstructions
	if len(policy.schemas) > 0 {
		prompt = toolInstructions
		if policy.forced != "" {
			prompt += "Call only this required function: " + policy.forced + ".\n"
		}
		if policy.single {
			prompt += "Return at most one tool call.\n"
		}
		if policy.output != nil && !policy.required {
			prompt += "For a direct answer, encode a JSON object matching response_format as the content string.\n"
		}
	} else if policy.output != nil {
		prompt += "Return only a JSON object matching response_format, without Markdown fences.\n"
	}
	var previous *acp.Result
	for {
		answer, err := run(prompt)
		if err != nil {
			if errors.Is(err, acp.ErrOption) {
				return nil, nil, "", err
			}
			log.Printf("AGY failed: %v", err)
			return nil, nil, "", errors.New("AGY failed; check agy login and agy models")
		}
		message, reason, err := policy.message(answer.Response, id)
		if previous != nil && previous.Usage != nil && answer.Usage != nil {
			answer.Usage.Input += previous.Usage.Input
			answer.Usage.Output += previous.Usage.Output
			answer.Usage.Total += previous.Usage.Total
		}
		if err == nil || previous != nil || ctx.Err() != nil {
			return answer, message, reason, err
		}
		previous = answer
		prompt += "Previous validation error: " + err.Error() + "\nRegenerate valid JSON following the instructions above.\n"
	}
}

func (policy toolPolicy) message(raw, id string) (map[string]any, string, error) {
	message := map[string]any{"role": "assistant"}
	if len(policy.schemas) == 0 {
		return policy.content(raw)
	}
	var reply toolReply
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```json") && strings.HasSuffix(raw, "```") {
		raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(raw, "```json"), "```"))
	}
	if err := json.Unmarshal([]byte(raw), &reply); err != nil {
		return nil, "", errors.New("agy returned an invalid tool response")
	}
	if len(reply.ToolCalls) == 0 {
		if policy.required || reply.Content == nil {
			return nil, "", errors.New("agy returned no required tool call")
		}
		return policy.content(*reply.Content)
	}
	if policy.single && len(reply.ToolCalls) > 1 {
		return nil, "", errors.New("parallel_tool_calls=false allows only one function call")
	}
	calls := make([]any, 0, len(reply.ToolCalls))
	for index, call := range reply.ToolCalls {
		schema := policy.schemas[call.Name]
		if schema == nil || (policy.forced != "" && policy.forced != call.Name) {
			return nil, "", errors.New("agy returned a function not allowed by tools or tool_choice")
		}
		value, err := jsonschema.UnmarshalJSON(bytes.NewReader(call.Arguments))
		args, ok := value.(map[string]any)
		if err != nil || !ok || schema.Validate(args) != nil {
			return nil, "", errors.New("invalid arguments for " + call.Name + ": expected an object matching parameters")
		}
		calls = append(calls, map[string]any{
			"id":       id + "-" + strconv.Itoa(index),
			"type":     "function",
			"function": map[string]string{"name": call.Name, "arguments": string(call.Arguments)},
		})
	}
	message["content"] = nil
	message["tool_calls"] = calls
	return message, "tool_calls", nil
}
