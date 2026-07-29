package agent

import (
	"context"
	"os"
	"testing"

	"google.golang.org/adk/v2/agent"
)

func TestConfigFromEnv(t *testing.T) {
	os.Setenv("GOOGLE_CLOUD_PROJECT", "test-project-123")
	os.Setenv("GOOGLE_CLOUD_LOCATION", "us-central1")
	os.Setenv("GEMINI_MODEL", "gemini-3.6-flash")
	defer func() {
		os.Unsetenv("GOOGLE_CLOUD_PROJECT")
		os.Unsetenv("GOOGLE_CLOUD_LOCATION")
		os.Unsetenv("GEMINI_MODEL")
	}()

	cfg := ConfigFromEnv()
	if cfg.Project != "test-project-123" {
		t.Errorf("expected Project test-project-123, got %s", cfg.Project)
	}
	if cfg.Location != "us-central1" {
		t.Errorf("expected Location us-central1, got %s", cfg.Location)
	}
	if cfg.Model != "gemini-3.6-flash" {
		t.Errorf("expected Model gemini-3.6-flash, got %s", cfg.Model)
	}
}

func TestNewClient_MissingConfigError(t *testing.T) {
	ctx := context.Background()
	cfg := Config{} // Missing Project and Location

	client, err := NewClient(ctx, cfg)
	if err == nil {
		t.Errorf("expected error for missing GOOGLE_CLOUD_PROJECT and GOOGLE_CLOUD_LOCATION, got nil")
	}
	if client != nil {
		t.Errorf("expected nil client on config error, got %v", client)
	}
}

func TestFunctionTool(t *testing.T) {
	type DummyArgs struct {
		Message string `json:"message"`
	}
	type DummyResult struct {
		Reply string `json:"reply"`
	}

	dummyFn := func(ctx agent.Context, args DummyArgs) (DummyResult, error) {
		return DummyResult{Reply: "Hello: " + args.Message}, nil
	}

	tl, err := NewFunctionTool("dummy_tool", "A dummy tool for testing", dummyFn)
	if err != nil {
		t.Fatalf("failed to create function tool: %v", err)
	}
	if tl == nil {
		t.Fatalf("expected non-nil tool.Tool")
	}
}

func TestParseStructuredResponse(t *testing.T) {
	type AuditReport struct {
		RiskLevel string `json:"risk_level"`
		Count     int    `json:"count"`
	}

	jsonStr := `{"risk_level":"LOW","count":5}`
	report, err := ParseStructuredResponse[AuditReport](jsonStr)
	if err != nil {
		t.Fatalf("unexpected error parsing structured response: %v", err)
	}
	if report.RiskLevel != "LOW" {
		t.Errorf("expected RiskLevel LOW, got %s", report.RiskLevel)
	}
	if report.Count != 5 {
		t.Errorf("expected Count 5, got %d", report.Count)
	}
}
