package openai

import (
	"encoding/json"
	"errors"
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

func (policy *toolPolicy) configureOutput(format *responseFormat) error {
	var raw json.RawMessage
	if format != nil {
		switch format.Type {
		case "text":
		case "json_object":
			raw = json.RawMessage(`{"type":"object"}`)
		case "json_schema":
			spec := format.JSONSchema
			if spec == nil || !functionName.MatchString(spec.Name) || len(spec.Schema) == 0 {
				return errors.New("json_schema requires a valid name and schema")
			}
			raw = spec.Schema
		default:
			return errors.New("expected text, json_object or json_schema")
		}
	}
	if raw != nil {
		var root struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(raw, &root) != nil || (root.Type != "" && root.Type != "object") {
			return errors.New("response schema must describe an object")
		}
		schema, err := compileParameters(raw)
		if err != nil {
			return errors.New("invalid response schema or external reference")
		}
		policy.output = schema
	}
	return nil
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
