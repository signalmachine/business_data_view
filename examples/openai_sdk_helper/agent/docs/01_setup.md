# 01 - Getting Started & Client Setup

This guide introduces the `agent` helper package and details how to initialize and configure the client wrapper.

---

## What is the `agent` Helper?

The `agent` package is a helper wrapper for the official OpenAI Go SDK (`github.com/openai/openai-go/v3`). Directly using the SDK's Responses API can result in verbose setup and repetitive history bookkeeping across your application. 

The `agent` helper solves this by:
1. **Encapsulating Client State**: Setting defaults for instructions, model, and iteration caps in a single struct.
2. **Automating the Loop**: Automatically orchestrating request, status checks, concurrent tool dispatches, and history synchronization.

---

## Installation

Add the official OpenAI Go SDK and the JSON Schema generator dependency to your project:

```bash
go get github.com/openai/openai-go/v3
go get github.com/invopop/jsonschema
```

---

## Initialization

You instantiate the helper's client by wrapping a configured instance of `openai.Client`.

```go
package main

import (
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	
	"yourmodule/agent"
)

func main() {
	// 1. Initialize the official client
	oai := openai.NewClient(
		option.WithAPIKey("your-openai-api-key"),
	)
	
	// 2. Wrap it with the agent helper
	client := agent.New(oai, "gpt-4o-mini")
	
	// 3. Configure defaults
	client.Instructions = "You are a specialized financial audit assistant."
	client.MaxToolIterations = 8 // Stop executing recursive tool calls after 8 steps
}
```

### Configuration Options
- **`OAI`**: The underlying `openai.Client` instance (passed by value).
- **`Model`**: The target OpenAI model (e.g. `gpt-4o-mini` or reasoning models like `o3-mini`).
- **`Instructions`**: The developer/system instructions sent on every API turn. For variations in instructions, construct separate `*agent.Client` instances.
- **`MaxToolIterations`**: Caps how many sequential tool call execution loops the agent can execute in a single turn before failing. Defaults to `8`.
