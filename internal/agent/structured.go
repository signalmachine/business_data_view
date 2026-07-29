package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/invopop/jsonschema"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

// SchemaFor generates a strict-mode-compliant JSON schema for T.
func SchemaFor[T any]() map[string]any {
	reflector := jsonschema.Reflector{AllowAdditionalProperties: false, DoNotReference: true}
	var v T
	data, err := json.Marshal(reflector.Reflect(v))
	if err != nil {
		panic(fmt.Sprintf("agent.SchemaFor: failed to marshal schema for %T: %v", v, err))
	}
	var out map[string]any
	err = json.Unmarshal(data, &out)
	if err != nil {
		panic(fmt.Sprintf("agent.SchemaFor: failed to unmarshal schema for %T: %v", v, err))
	}
	makeStrict(out)
	return out
}

func makeStrict(schema map[string]any) {
	if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) == 2 {
		var nullIdx = -1
		var nonNullIdx = -1
		for idx, item := range oneOf {
			if m, ok := item.(map[string]any); ok {
				if m["type"] == "null" {
					nullIdx = idx
				} else {
					nonNullIdx = idx
				}
			}
		}
		if nullIdx != -1 && nonNullIdx != -1 {
			nonNullSchema := oneOf[nonNullIdx].(map[string]any)
			for k, v := range nonNullSchema {
				schema[k] = v
			}
			origType := nonNullSchema["type"]
			schema["type"] = []any{origType, "null"}
			delete(schema, "oneOf")
		}
	}

	if _, ok := schema["properties"]; ok {
		schema["additionalProperties"] = false
	}

	if props, ok := schema["properties"].(map[string]any); ok {
		required := make([]string, 0, len(props))
		for name, val := range props {
			required = append(required, name)
			if sub, ok := val.(map[string]any); ok {
				makeStrict(sub)
			}
		}
		sort.Strings(required)
		schema["required"] = required
	}

	if items, ok := schema["items"].(map[string]any); ok {
		makeStrict(items)
	}

	for _, key := range []string{"oneOf", "anyOf", "allOf"} {
		if comb, ok := schema[key].([]any); ok {
			for _, item := range comb {
				if sub, ok := item.(map[string]any); ok {
					makeStrict(sub)
				}
			}
		}
	}
}

// Structured runs a single-turn request constrained to a JSON schema and unmarshals the result into T.
func Structured[T any](ctx context.Context, c *Client, schemaName string, schema map[string]any, input string) (T, *responses.Response, error) {
	var zero T
	params := responses.ResponseNewParams{
		Model: shared.ResponsesModel(c.Model),
		Input: responses.ResponseNewParamsInputUnion{OfString: openai.String(input)},
		Text: responses.ResponseTextConfigParam{
			Format: responses.ResponseFormatTextConfigParamOfJSONSchema(schemaName, schema),
		},
	}
	if c.Instructions != "" {
		params.Instructions = openai.String(c.Instructions)
	}
	resp, err := c.OAI.Responses.New(ctx, params)
	if err != nil {
		return zero, nil, fmt.Errorf("agent: structured request: %w", err)
	}
	if err := checkStatus(resp); err != nil {
		return zero, resp, err
	}
	var out T
	if err := json.Unmarshal([]byte(OutputText(resp)), &out); err != nil {
		return zero, resp, fmt.Errorf("agent: unmarshal structured output: %w", err)
	}
	return out, resp, nil
}
