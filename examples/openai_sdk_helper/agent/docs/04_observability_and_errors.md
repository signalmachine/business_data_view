# 04 - Observability and Error Handling

This guide explains how to trace tool executions and how to intercept and handle model failure statuses.

---

## Observability Hooks

The `agent` helper provides a clean mechanism to listen to tool execution lifecycles:
1. **`OnToolCall`** fires sequentially in original call order *before* tool handlers dispatch concurrently, enabling you to show loading indicators or log start times.
2. **`OnToolResult`** fires sequentially in original call order *after* tool executions complete, receiving the exact string output sent to the model (including the formatted error JSON if the tool failed).

This ensures hooks always run sequentially in call order and do not require custom synchronization logic.

```go
hooks := &agent.Hooks{
	OnToolCall: func(name, args string) {
		fmt.Printf("[TRACER] Dispatching tool %s with args: %s\n", name, args)
	},
	OnToolResult: func(name, result string, err error) {
		if err != nil {
			fmt.Printf("[TRACER] Tool %s failed: %v\n", name, err)
		} else {
			fmt.Printf("[TRACER] Tool %s succeeded, length: %d\n", name, len(result))
		}
	},
}

// Pass hooks to any run function:
client.Run(ctx, items, tools, hooks)
```

---

## Status and Error Handling

A response can return without a standard Go error but still be logically failed or cancelled. The helper automatically validates terminal statuses inside `checkStatus`:

1. **`responses.ResponseStatusFailed`**: Returns a descriptive error containing the API error message and code.
2. **`responses.ResponseStatusCancelled`**: Returns a cancellation error.
3. **`responses.ResponseStatusIncomplete`**: Returns an `agent.IncompleteResponseError`.

### Recovering Incomplete Responses

Incomplete turns (e.g. due to content filters or token limit exhaustion) might still contain partial outputs. Rather than throwing away the entire response, you can type-assert the error and recover the partial content:

```go
result, err := client.Run(ctx, items, tools, nil)
if err != nil {
	var incomplete *agent.IncompleteResponseError
	if errors.As(err, &incomplete) {
		// Capture partial generated text
		partialText := agent.OutputText(incomplete.Response)
		fmt.Printf("Warning: Response was incomplete, partial text: %s\n", partialText)
	}
	log.Fatal(err)
}
```
*Note: Value-type fields in the OpenAI SDK mean pointers to errors like `resp.Error` and `resp.IncompleteDetails` are values, and cannot be evaluated against `nil`. The package handles this internal validation automatically.*
