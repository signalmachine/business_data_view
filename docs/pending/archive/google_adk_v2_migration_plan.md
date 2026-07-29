# Implementation Plan: Clean Migration to Google Go ADK v2 (`google.golang.org/adk/v2`) with Vertex AI Backend [COMPLETED]

This document details the complete architectural and technical plan for migrating the `internal/agent` package from the legacy OpenAI Go SDK (`github.com/openai/openai-go/v3`) to **Google Go ADK v2** (`google.golang.org/adk/v2`) powered by **Google GenAI SDK** (`google.golang.org/genai`) and Vertex AI.

To ensure a clean migration, the existing `internal/agent` package files will be **completely deleted** and replaced with new files built natively for Google Go ADK v2.

---

## 1. Objectives & Architectural Decisions

1. **Complete Removal of Legacy Agent Code:** Delete all files in `internal/agent/` to avoid legacy abstraction leakage or dead code.
2. **Google Go ADK v2 Adoption:** Build the new agent package around `google.golang.org/adk/v2` and `google.golang.org/genai`.
3. **Vertex AI Model Backend:** Use `gemini.NewModel` with `genai.BackendVertexAI`, dynamically loading GCP settings from `.env`.
4. **Environment-Driven Configuration:** Model name (`GEMINI_MODEL`), GCP Project (`GOOGLE_CLOUD_PROJECT`), and GCP Location (`GOOGLE_CLOUD_LOCATION`) will be configured via `.env` without any hardcoded values in Go source files.

---

## 2. Environment Configuration

### [MODIFY] [.env.example](file:///d:/TALLY_PROJECTS/business_data_view/.env.example)

Remove `OPENAI_API_KEY` and replace with Vertex AI / Gemini configuration:

```ini
# Google Cloud Vertex AI & Gemini Configuration (ADK v2)
# ------------------------------------------------------------------------------
# GCP Project ID for Vertex AI authentication
GOOGLE_CLOUD_PROJECT=your-gcp-project-id

# GCP Region location for Vertex AI (e.g. us-central1, asia-south1)
GOOGLE_CLOUD_LOCATION=us-central1

# Gemini model identifier (e.g. gemini-3.6-flash)
GEMINI_MODEL=gemini-3.6-flash

# Path to Service Account JSON key (optional for local dev if ADC is not configured)
# GOOGLE_APPLICATION_CREDENTIALS=C:\path\to\sa-key.json
```

---

## 3. Dependency Management

### [MODIFY] [go.mod](file:///d:/TALLY_PROJECTS/business_data_view/go.mod)

1. Remove legacy OpenAI dependency:
   - `github.com/openai/openai-go/v3`
2. Add Google Go ADK v2 and GenAI SDK dependencies:
   - `google.golang.org/adk/v2`
   - `google.golang.org/genai`
3. Execute `go mod tidy` to clean up indirect dependencies.

---

## 4. Complete Package Replacement (`internal/agent/`)

### Step 4.1: Delete Existing OpenAI Agent Package Files

The following files will be **completely removed**:
- `internal/agent/client.go`
- `internal/agent/run.go`
- `internal/agent/chained.go`
- `internal/agent/stream.go`
- `internal/agent/structured.go`
- `internal/agent/tool.go`
- `internal/agent/dispatch.go`
- `internal/agent/text.go`
- `internal/agent/status.go`
- `internal/agent/message.go`
- `internal/agent/hooks.go`
- `internal/agent/agent_test.go`

---

### Step 4.2: Create New Google Go ADK v2 Package Files

New files will be created under `internal/agent/`:

#### 1. [NEW] `internal/agent/config.go`
- Holds configuration struct `Config`:
  ```go
  type Config struct {
      Project  string
      Location string
      Model    string
  }

  func ConfigFromEnv() Config {
      model := os.Getenv("GEMINI_MODEL")
      if model == "" {
          model = "gemini-3.6-flash"
      }
      return Config{
          Project:  os.Getenv("GOOGLE_CLOUD_PROJECT"),
          Location: os.Getenv("GOOGLE_CLOUD_LOCATION"),
          Model:    model,
      }
  }
  ```

#### 2. [NEW] `internal/agent/client.go`
- Manages `Client` wrapper and model initialization via Vertex AI:
  ```go
  package agent

  import (
      "context"
      "fmt"
      "google.golang.org/adk/v2/model/gemini"
      "google.golang.org/genai"
  )

  type Client struct {
      model *gemini.Model
      cfg   Config
  }

  func NewClient(ctx context.Context, cfg Config) (*Client, error) {
      if cfg.Project == "" || cfg.Location == "" {
          return nil, fmt.Errorf("agent: missing GOOGLE_CLOUD_PROJECT or GOOGLE_CLOUD_LOCATION")
      }
      m, err := gemini.NewModel(ctx, cfg.Model, &genai.ClientConfig{
          Backend:  genai.BackendVertexAI,
          Project:  cfg.Project,
          Location: cfg.Location,
      })
      if err != nil {
          return nil, fmt.Errorf("agent: failed to initialize Vertex AI Gemini model: %w", err)
      }
      return &Client{model: m, cfg: cfg}, nil
  }
  ```

#### 3. [NEW] `internal/agent/agent.go`
- Constructs Google Go ADK v2 Agent instances using `adk.NewLLMAgent` (or equivalent ADK v2 factory):
  - Configured with system instructions and tools.
  - Exposes `Run(ctx context.Context, prompt string) (string, error)`.

#### 4. [NEW] `internal/agent/tool.go`
- Provides tools integration for ADK v2 function declarations and dispatch handlers.

#### 5. [NEW] `internal/agent/structured.go`
- Provides structured JSON response handling using Gemini response schema format (`ResponseMIMEType: "application/json"`).

#### 6. [NEW] `internal/agent/agent_test.go`
- Modern table-driven unit tests verifying client initialization, config validation, and tool declarations under ADK v2.

---

## 5. Server HTTP Handler Integration

### [MODIFY] [cmd/server/main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go)

1. **Remove Imports:**
   Remove `github.com/openai/openai-go/v3` and related subpackages.
2. **Update `handleAIDigest()`:**
   - Read GCP environment variables (`GOOGLE_CLOUD_PROJECT`, `GOOGLE_CLOUD_LOCATION`, `GEMINI_MODEL`).
   - If `GOOGLE_CLOUD_PROJECT` is not set, gracefully return the standard fallback audit summary.
   - Initialize ADK v2 agent client using `agent.NewClient(r.Context(), cfg)`.
   - Call `agentClient.Run(r.Context(), prompt)` to execute the compliance audit digest prompt.

---

## 6. Verification Plan

### Automated Tests
- Run unit test suite:
  ```bash
  go test -v ./internal/agent/...
  ```
- Build full monorepo binaries:
  ```bash
  go build ./...
  ```
- Run race detector:
  ```bash
  go test -race ./...
  ```

### Manual Integration Verification
1. Configure `.env` with GCP Project credentials and Vertex AI details.
2. Run `gcloud auth application-default login` (if using local user credentials).
3. Start core server (`go run ./cmd/server`).
4. Issue POST request to `/api/v1/ai/digest` with audit JSON payload and verify Vertex AI Gemini response output.
