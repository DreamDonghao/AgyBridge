package main

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type responseFormat struct {
	Type       string `json:"type"`
	JSONSchema *struct {
		Name   string          `json:"name"`
		Schema json.RawMessage `json:"schema"`
		Strict *bool           `json:"strict"`
	} `json:"json_schema"`
}

func (policy *toolPolicy) outputSchema(format *responseFormat) (json.RawMessage, error) {
	var raw json.RawMessage
	if format != nil {
		switch format.Type {
		case "text":
		case "json_object":
			raw = json.RawMessage(`{"type":"object"}`)
		case "json_schema":
			spec := format.JSONSchema
			if spec == nil || !functionName.MatchString(spec.Name) || len(spec.Schema) == 0 {
				return nil, errors.New("json_schema requires a valid name and schema")
			}
			raw = spec.Schema
		default:
			return nil, errors.New("expected text, json_object or json_schema")
		}
	}
	if raw != nil {
		var root struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(raw, &root) != nil || (root.Type != "" && root.Type != "object") {
			return nil, errors.New("response schema must describe an object")
		}
		schema, err := compileParameters(raw)
		if err != nil {
			return nil, errors.New("invalid response schema or external reference")
		}
		policy.output = schema
	}
	if len(policy.schemas) == 0 {
		return raw, nil
	}
	var names []string
	for name := range policy.schemas {
		if policy.forced == "" || name == policy.forced {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	calls := map[string]any{
		"type": "array", "minItems": 1,
		"items": map[string]any{
			"type": "object", "required": []string{"name", "arguments"},
			"properties": map[string]any{
				"name":      map[string]any{"type": "string", "enum": names},
				"arguments": map[string]string{"type": "object"},
			},
		},
	}
	if policy.single {
		calls["maxItems"] = 1
	}
	properties := map[string]any{"tool_calls": calls}
	envelope := map[string]any{"type": "object", "properties": properties}
	if policy.required {
		envelope["required"] = []string{"tool_calls"}
	} else {
		properties["content"] = map[string]string{"type": "string"}
		envelope["oneOf"] = []any{
			map[string]any{"required": []string{"content"}},
			map[string]any{"required": []string{"tool_calls"}},
		}
	}
	return json.Marshal(envelope)
}

func (policy toolPolicy) content(text string) (map[string]any, string, error) {
	if policy.output != nil {
		value, err := jsonschema.UnmarshalJSON(strings.NewReader(text))
		object, ok := value.(map[string]any)
		if err != nil || !ok || policy.output.Validate(object) != nil {
			return nil, "", errors.New("AGY content does not match response_format")
		}
	}
	return map[string]any{"role": "assistant", "content": text}, "stop", nil
}
