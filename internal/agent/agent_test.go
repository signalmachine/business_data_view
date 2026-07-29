package agent_test

import (
	"context"
	"encoding/json"
	"testing"

	"business_data_view/internal/agent"
)

type TestSchema struct {
	Title   string   `json:"title"`
	Score   float64  `json:"score"`
	TagList []string `json:"tag_list"`
}

func TestSchemaFor(t *testing.T) {
	schema := agent.SchemaFor[TestSchema]()
	if schema["type"] != "object" {
		t.Errorf("expected object schema type, got %v", schema["type"])
	}
	if schema["additionalProperties"] != false {
		t.Errorf("expected additionalProperties false under strict mode")
	}
	req, ok := schema["required"].([]string)
	if !ok || len(req) != 3 {
		t.Errorf("expected 3 required fields in sorted order, got %v", req)
	}
}

func TestNewToolSet(t *testing.T) {
	tool1 := agent.Tool{Name: "tool1", Description: "first tool"}
	tool2 := agent.Tool{Name: "tool2", Description: "second tool"}

	ts := agent.NewToolSet(tool1, tool2)
	lookup, ok := ts.Lookup("tool1")
	if !ok || lookup.Name != "tool1" {
		t.Errorf("failed to lookup registered tool")
	}

	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic on duplicate tool registration")
		}
	}()
	_ = agent.NewToolSet(tool1, tool1)
}

func TestToolSet_LookupAndExecute(t *testing.T) {
	executed := false
	handler := func(ctx context.Context, rawArgs json.RawMessage) (string, error) {
		executed = true
		return `{"status":"ok"}`, nil
	}

	tool := agent.Tool{
		Name:        "test_tool",
		Description: "A test tool",
		Handler:     handler,
	}

	ts := agent.NewToolSet(tool)

	found, ok := ts.Lookup("test_tool")
	if !ok || found.Name != "test_tool" {
		t.Fatalf("expected to find test_tool")
	}

	_, ok = ts.Lookup("unknown_tool")
	if ok {
		t.Errorf("expected false for unknown_tool")
	}

	out, err := found.Handler(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected handler error: %v", err)
	}
	if !executed {
		t.Errorf("expected tool handler execution flag to be true")
	}
	if out != `{"status":"ok"}` {
		t.Errorf("expected handler output `{\"status\":\"ok\"}`, got %s", out)
	}
}

func TestMessageHelpers(t *testing.T) {
	userMsg := agent.UserMessage("Hello user")
	devMsg := agent.DeveloperMessage("Dev instruction")
	asstMsg := agent.AssistantMessage("Assistant response")

	if userMsg.OfMessage == nil {
		t.Errorf("expected userMsg OfMessage non-nil")
	}
	if devMsg.OfMessage == nil {
		t.Errorf("expected devMsg OfMessage non-nil")
	}
	if asstMsg.OfMessage == nil {
		t.Errorf("expected asstMsg OfMessage non-nil")
	}

	ptr := agent.StringPtr("test_string")
	if ptr == nil || *ptr != "test_string" {
		t.Errorf("expected StringPtr to return pointer to 'test_string'")
	}
}

