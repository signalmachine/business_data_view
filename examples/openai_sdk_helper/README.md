# OpenAI Go SDK Helper Package (`agent`)

This repository contains the `agent` package—a robust, production-ready developer helper package for the official OpenAI Go SDK (`github.com/openai/openai-go/v3`). 

## Purpose

The official OpenAI Go SDK is comprehensive but can be verbose when building AI agent systems. The `/v1/responses` API (Responses API) requires manual bookkeeping of conversation items, schema generation adjustments for Strict Mode, and orchestration of concurrent tool executions. 

This `agent` helper package reduces this verbosity and enforces strict software engineering best practices by:
- Managing client state (model configuration, system instructions, and tool iteration caps).
- Automating the execution loop for both self-managed history (`Run`) and server-chained history (`RunChained`).
- Generating strict JSON schemas (`SchemaFor`) recursively traversing structs and array items, ensuring alphabetically ordered required parameters and support for nullable optional parameters.
- Dispatched tool invocations concurrently in an order-stable manner to preserve prompt-cache stability.
- Intercepting failed, cancelled, and incomplete response statuses automatically and wrapping them into structured Go errors (allowing callers to recover partial text from incomplete turns).

---

## Codebase Structure

```
openai_sdk_helper/
├── agent/                  # Core helper package (copy this folder to new projects)
│   ├── docs/               # Modular developer guides
│   │   ├── 01_setup.md
│   │   ├── 02_tools_and_schemas.md
│   │   ├── 03_conversation_modes.md
│   │   ├── 04_observability_and_errors.md
│   │   └── 05_database_integration.md
│   ├── client.go           # Wrapper configuration for *openai.Client
│   ├── status.go           # Terminal response status checkers & custom errors
│   ├── tool.go             # Tool and order-stable ToolSet definitions
│   ├── message.go          # Message parameter constructors
│   ├── hooks.go            # Sequential tracing callbacks
│   ├── dispatch.go         # Concurrent tool execution dispatcher
│   ├── text.go             # Helper to safely aggregate turn output text
│   ├── run.go              # Self-managed conversation agent loop
│   ├── chained.go          # Server-chained conversation agent loop
│   ├── stream.go           # Streaming agent execution loop
│   ├── structured.go       # Strict JSON Schema compiler and extraction turn
│   └── agent_test.go       # Unit test suite verifying package logic
├── go.mod                  # Module requirements (pinned to openai-go/v3@v3.41.0)
└── main.go                 # Interactive CLI demo showcasing all library features
```

---

## The Demo Application (`main.go`)

The root `main.go` file is configured as a comprehensive test bed to experiment with the different modes of the Responses API. It showcases:
1. **Feature 1: Strict JSON Schema Reflection** (`agent.SchemaFor`)
2. **Feature 2: Self-Managed Turn Execution** (`client.Run`)
3. **Feature 3: Server-Chained Conversations** (`client.RunChained`)
4. **Feature 4: Real-time Output Streaming** (`client.RunStreaming`)
5. **Feature 5: Structured Data Extraction** (`agent.Structured`)

---

## Running the Application

### 1. Verification (Unit Tests)
Before running, you can verify that all components compile and execute correctly by running the unit tests:

```bash
go test -v ./agent/...
```

### 2. Local Demo Run (Without API Key)
You can run the application directly to check compilation and view the generated strict tool schema. If `OPENAI_API_KEY` is not present, it will display the schema and exit gracefully:

```bash
go run main.go
```

### 3. Full Demo Run (With API Key)
To run the live API integrations, export your OpenAI API key and execute the runner:

```bash
# On Linux/macOS
export OPENAI_API_KEY="your-key-here"
go run main.go

# On Windows (PowerShell)
$env:OPENAI_API_KEY="your-key-here"
go run main.go
```
