package main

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
)

const toolInstructions = `本请求包含 OpenAI 工具定义。按系统和开发者消息的要求决定动作。不要在本地执行这些工具。
只输出一个 JSON 对象：
- 调用工具：{"tool_calls":[{"name":"工具名","arguments":{"参数":"值"}}]}
- 无需工具且允许直接回答：{"content":"回复正文"}
arguments 必须是符合对应 parameters JSON Schema 的对象。只能使用请求 tools 里声明的函数名和参数。若 tool_choice 是 required，须返回工具调用。保留用户要求的语言，不要加 Markdown 代码围栏。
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

func (policy toolPolicy) complete(ctx context.Context, id string, run func(string) (*result, error)) (*result, map[string]any, string, error) {
	prompt := textInstructions
	if len(policy.schemas) > 0 {
		prompt = toolInstructions
		if policy.forced != "" {
			prompt += "必须调用且只能调用函数：" + policy.forced + "。\n"
		}
		if policy.single {
			prompt += "本轮最多返回一个工具调用。\n"
		}
		if policy.output != nil && !policy.required {
			prompt += "直接回答时 content 字符串必须是符合 response_format 的 JSON 对象序列化结果。\n"
		}
	} else if policy.output != nil {
		prompt += "只返回符合 response_format 的 JSON 对象，不使用代码围栏。\n"
	}
	var previous *result
	for {
		answer, err := run(prompt)
		if err != nil {
			log.Printf("AGY failed: %v", err)
			return nil, nil, "", errors.New("AGY failed; check agy login and agy models")
		}
		message, reason, err := policy.message(*answer.Response, id)
		if previous != nil && previous.Usage != nil && answer.Usage != nil {
			answer.Usage.Input += previous.Usage.Input
			answer.Usage.Output += previous.Usage.Output
			answer.Usage.Total += previous.Usage.Total
		}
		if err == nil || previous != nil || ctx.Err() != nil {
			return answer, message, reason, err
		}
		previous = answer
		prompt += "上次输出未通过校验：" + err.Error() + "。请重新生成符合上述要求的 JSON。\n"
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
