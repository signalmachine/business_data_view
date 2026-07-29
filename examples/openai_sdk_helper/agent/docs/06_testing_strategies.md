# 06 - Testing Strategies & Mocking Patterns

This guide explains how to test your AI agents, verify tool handlers, and mock SDK calls deterministically.

---

## Testing Tool Handlers (Table-Driven)

Tool handlers are plain Go functions. You can test them directly using table-driven tests without spinning up a mock OpenAI client or calling the live API.

```go
package myapp

import (
	"context"
	"encoding/json"
	"testing"
)

func TestLookupToolHandler(t *testing.T) {
	// 1. Setup mock search logic
	mockSearch := func(query string, limit int) ([]string, error) {
		if query == "stripe" {
			return []string{"tx-101: Stripe deposit"}, nil
		}
		return []string{}, nil
	}

	tool := lookupTool(mockSearch)

	tests := []struct {
		name    string
		args    string
		want    string
		wantErr bool
	}{
		{
			name:    "Valid arguments",
			args:    `{"query": "stripe", "limit": 1}`,
			want:    `["tx-101: Stripe deposit"]`,
			wantErr: false,
		},
		{
			name:    "Missing query",
			args:    `{"limit": 1}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tool.Handler(context.Background(), json.RawMessage(tt.args))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Handler() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("Handler() got = %q, want %q", got, tt.want)
			}
		})
	}
}
```

---

## Mocking the OpenAI SDK (Network Layer Mocks)

To test execution loops (`Run`, `RunChained`, `RunStreaming`) without executing real API calls, inject a mock HTTP client into the SDK initialization using `option.WithHTTPClient`.

```go
package myapp

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"openai_sdk_helper/agent"
)

// RoundTripFunc implements http.RoundTripper for inline mocking
type RoundTripFunc func(req *http.Request) *http.Response

func (f RoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req), nil
}

func TestAgentRunMocked(t *testing.T) {
	// 1. Setup mocked HTTP response payload representing the Responses API output
	mockResponseJSON := `{
		"id": "resp_123",
		"status": "completed",
		"output": [
			{
				"type": "message",
				"content": [
					{
						"type": "output_text",
						"text": "Hello! I am a mocked agent response."
					}
				]
			}
		]
	}`

	mockHttpClient := &http.Client{
		Transport: RoundTripFunc(func(req *http.Request) *http.Response {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString(mockResponseJSON)),
				Header:     make(http.Header),
			}
		}),
	}

	// 2. Wrap mock client into the helper client
	oai := openai.NewClient(
		option.WithAPIKey("mock-key"),
		option.WithHTTPClient(mockHttpClient),
	)
	client := agent.New(oai, "gpt-4o-mini")

	// 3. Execute Run loop
	result, err := client.Run(context.Background(), nil, agent.NewToolSet(), nil)
	if err != nil {
		t.Fatalf("expected no run error, got: %v", err)
	}

	gotText := agent.OutputText(result.Response)
	if gotText != "Hello! I am a mocked agent response." {
		t.Errorf("unexpected output text: %q", gotText)
	}
}
```

---

## Database Testing (SQLite In-Memory)

When testing tool handlers that query databases, test against a real SQLite in-memory database to avoid mocks while guaranteeing isolated, side-effect-free test runs.

```go
package myapp

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite" // Pure Go SQLite driver
)

func TestDatabaseTool(t *testing.T) {
	// 1. Open an isolated in-memory SQLite database
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory db: %v", err)
	}
	defer db.Close()

	// 2. Setup schema
	_, err = db.Exec(`CREATE TABLE transactions (id TEXT PRIMARY KEY, value TEXT) STRICT;`)
	if err != nil {
		t.Fatalf("failed to setup schema: %v", err)
	}

	// 3. Seed test records
	_, err = db.Exec(`INSERT INTO transactions VALUES ('tx_01', 'Stripe payout');`)
	if err != nil {
		t.Fatalf("failed to seed data: %v", err)
	}

	// 4. Run verification queries directly using DBTX (compatible with *sql.DB and *sql.Tx)
	var value string
	err = db.QueryRowContext(context.Background(), "SELECT value FROM transactions WHERE id = ?", "tx_01").Scan(&value)
	if err != nil {
		t.Fatalf("failed to query records: %v", err)
	}

	if value != "Stripe payout" {
		t.Errorf("expected 'Stripe payout', got: %q", value)
	}
}
```
