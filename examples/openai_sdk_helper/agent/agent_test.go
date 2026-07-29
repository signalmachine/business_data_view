package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/openai/openai-go/v3/responses"
)

type NestedStruct struct {
	Count int    `json:"count"`
	Type  string `json:"type"`
}

type TestArgs struct {
	Query          string         `json:"query" jsonschema_description:"The search term"`
	Limit          *int           `json:"limit" jsonschema:"nullable" jsonschema_description:"Limit results"`
	Nested         NestedStruct   `json:"nested"`
	List           []NestedStruct `json:"list"`
	NullableNested *NestedStruct  `json:"nullable_nested" jsonschema:"nullable"`
}

func TestSchemaFor(t *testing.T) {
	schema := SchemaFor[TestArgs]()

	// 1. Verify schema is an object
	if schema["type"] != "object" {
		t.Errorf("expected type to be object, got %v", schema["type"])
	}

	// 2. Verify additionalProperties is false
	if schema["additionalProperties"] != false {
		t.Errorf("expected additionalProperties to be false, got %v", schema["additionalProperties"])
	}

	// 3. Verify all top level properties are in required
	required, ok := schema["required"].([]string)
	if !ok {
		t.Fatalf("expected required field to be a slice of strings")
	}

	expectedRequired := []string{"limit", "list", "nested", "nullable_nested", "query"}
	if len(required) != len(expectedRequired) {
		t.Errorf("expected required fields length %d, got %d", len(expectedRequired), len(required))
	}
	for i, r := range required {
		if r != expectedRequired[i] {
			t.Errorf("expected required field at %d to be %q, got %q", i, expectedRequired[i], r)
		}
	}

	// 4. Verify nested object properties are also made strict
	props := schema["properties"].(map[string]any)
	nestedSchema := props["nested"].(map[string]any)
	if nestedSchema["additionalProperties"] != false {
		t.Errorf("expected nested additionalProperties to be false, got %v", nestedSchema["additionalProperties"])
	}
	nestedRequired := nestedSchema["required"].([]string)
	if len(nestedRequired) != 2 || nestedRequired[0] != "count" || nestedRequired[1] != "type" {
		t.Errorf("expected nested required fields [count, type], got %v", nestedRequired)
	}

	// 5. Verify array of objects properties are made strict
	listSchema := props["list"].(map[string]any)
	itemsSchema := listSchema["items"].(map[string]any)
	if itemsSchema["additionalProperties"] != false {
		t.Errorf("expected list items additionalProperties to be false, got %v", itemsSchema["additionalProperties"])
	}
	itemsRequired := itemsSchema["required"].([]string)
	if len(itemsRequired) != 2 || itemsRequired[0] != "count" || itemsRequired[1] != "type" {
		t.Errorf("expected list items required fields [count, type], got %v", itemsRequired)
	}

	// 6. Verify nullable fields are conformed to type arrays containing "null" (OpenAI strict requirements)
	// Verify Limit is type-array nullable
	limitSchema := props["limit"].(map[string]any)
	limitType, ok := limitSchema["type"].([]any)
	if !ok || len(limitType) != 2 || limitType[0] != "integer" || limitType[1] != "null" {
		t.Errorf("expected limit type to be [integer, null], got %v", limitSchema["type"])
	}

	// Verify NullableNested is type-array nullable and made strict
	nullableNestedSchema := props["nullable_nested"].(map[string]any)
	nnType, ok := nullableNestedSchema["type"].([]any)
	if !ok || len(nnType) != 2 || nnType[0] != "object" || nnType[1] != "null" {
		t.Errorf("expected nullable_nested type to be [object, null], got %v", nullableNestedSchema["type"])
	}
	if nullableNestedSchema["additionalProperties"] != false {
		t.Errorf("expected nullable nested additionalProperties to be false, got %v", nullableNestedSchema["additionalProperties"])
	}
	nullableNestedRequired := nullableNestedSchema["required"].([]string)
	if len(nullableNestedRequired) != 2 || nullableNestedRequired[0] != "count" || nullableNestedRequired[1] != "type" {
		t.Errorf("expected nullable nested required fields [count, type], got %v", nullableNestedRequired)
	}
}

func TestCheckStatus(t *testing.T) {
	tests := []struct {
		name    string
		resp    responses.Response
		wantErr bool
		errType any
	}{
		{
			name: "Completed",
			resp: responses.Response{
				Status: responses.ResponseStatusCompleted,
			},
			wantErr: false,
		},
		{
			name: "Cancelled",
			resp: responses.Response{
				Status: responses.ResponseStatusCancelled,
			},
			wantErr: true,
		},
		{
			name: "Failed",
			resp: responses.Response{
				Status: responses.ResponseStatusFailed,
				Error: responses.ResponseError{
					Message: "api issue",
					Code:    "server_error",
				},
			},
			wantErr: true,
		},
		{
			name: "Incomplete",
			resp: responses.Response{
				Status: responses.ResponseStatusIncomplete,
				IncompleteDetails: responses.ResponseIncompleteDetails{
					Reason: "max_output_tokens",
				},
			},
			wantErr: true,
			errType: &IncompleteResponseError{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkStatus(&tt.resp)
			if (err != nil) != tt.wantErr {
				t.Errorf("checkStatus() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.errType != nil {
				var incomplete *IncompleteResponseError
				if !errors.As(err, &incomplete) {
					t.Errorf("expected IncompleteResponseError, got %T: %v", err, err)
				} else if incomplete.Reason != "max_output_tokens" {
					t.Errorf("expected IncompleteResponseError.Reason to be 'max_output_tokens', got %q", incomplete.Reason)
				}
			}
		})
	}
}

func TestOutputText(t *testing.T) {
	// Construct a dummy response
	respJSON := `{
		"output": [
			{
				"type": "message",
				"content": [
					{
						"type": "output_text",
						"text": "Hello world!"
					}
				]
			}
		]
	}`

	var resp responses.Response
	if err := json.Unmarshal([]byte(respJSON), &resp); err != nil {
		t.Fatalf("failed to unmarshal test response: %v", err)
	}

	txt := OutputText(&resp)
	if txt != "Hello world!" {
		t.Errorf("expected OutputText to return 'Hello world!', got %q", txt)
	}
}

func TestToolSetOrder(t *testing.T) {
	t1 := Tool{Name: "first", Description: "t1", Handler: func(ctx context.Context, args json.RawMessage) (string, error) { return "", nil }}
	t2 := Tool{Name: "second", Description: "t2", Handler: func(ctx context.Context, args json.RawMessage) (string, error) { return "", nil }}
	t3 := Tool{Name: "third", Description: "t3", Handler: func(ctx context.Context, args json.RawMessage) (string, error) { return "", nil }}

	ts := NewToolSet(t2, t3, t1)
	params := ts.params()

	if len(params) != 3 {
		t.Fatalf("expected 3 params, got %d", len(params))
	}

	// Verify order is preserved: second, third, first
	if params[0].OfFunction.Name != "second" {
		t.Errorf("expected first tool in params to be 'second', got %q", params[0].OfFunction.Name)
	}
	if params[1].OfFunction.Name != "third" {
		t.Errorf("expected second tool in params to be 'third', got %q", params[1].OfFunction.Name)
	}
	if params[2].OfFunction.Name != "first" {
		t.Errorf("expected third tool in params to be 'first', got %q", params[2].OfFunction.Name)
	}
}

func TestNewToolSetDuplicatePanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic on duplicate tool registration, but it did not panic")
		}
	}()
	t1 := Tool{Name: "duplicate", Handler: func(ctx context.Context, args json.RawMessage) (string, error) { return "", nil }}
	t2 := Tool{Name: "duplicate", Handler: func(ctx context.Context, args json.RawMessage) (string, error) { return "", nil }}
	_ = NewToolSet(t1, t2)
}

func TestAssistantMessage(t *testing.T) {
	msg := AssistantMessage("hello")
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("failed to marshal assistant message: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("failed to unmarshal assistant message JSON: %v", err)
	}
	if out["role"] != "assistant" {
		t.Errorf("expected role to be 'assistant', got %v", out["role"])
	}
}

func TestToolDisableStrict(t *testing.T) {
	tool := Tool{
		Name:          "test_tool",
		Description:   "a test tool",
		Schema:        map[string]any{"type": "object"},
		DisableStrict: true,
	}
	param := tool.toParam()
	if param.OfFunction == nil {
		t.Fatalf("expected OfFunction to be non-nil")
	}
	if param.OfFunction.Strict.Value != false {
		t.Errorf("expected Strict to be false when DisableStrict is true, got %v", param.OfFunction.Strict.Value)
	}
}
