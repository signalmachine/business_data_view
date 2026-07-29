package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/openai/openai-go/v3/responses"
)

type toolCallResult struct {
	call   responses.ResponseFunctionToolCall
	output string
	err    error
}

// dispatchAll runs every function call concurrently and returns results
// in original call order (indexed write, not append — order must never
// depend on which goroutine finishes first). No hooks fire here; see
// fireHooks.
//
// Concurrency assumes handlers are independent, side-effect-isolated
// calls — the common case for lookups and queries. If a specific tool
// must not run concurrently with others, serialize that inside the
// handler itself rather than changing this loop.
func dispatchAll(ctx context.Context, tools ToolSet, calls []responses.ResponseFunctionToolCall) []toolCallResult {
	results := make([]toolCallResult, len(calls))
	var wg sync.WaitGroup

	for i, call := range calls {
		wg.Add(1)
		go func(idx int, c responses.ResponseFunctionToolCall) {
			defer wg.Done()
			tool, ok := tools.Lookup(c.Name)
			var output string
			var err error
			if !ok {
				err = fmt.Errorf("agent: no tool registered for %q", c.Name)
			} else {
				output, err = tool.Handler(ctx, json.RawMessage(c.Arguments))
			}
			results[idx] = toolCallResult{call: c, output: output, err: err}
		}(i, call)
	}
	wg.Wait()
	return results
}
// toOutputItems converts dispatch results into function_call_output
// input items, preserving call order — required both for model
// coherence and for prompt-cache prefix stability across turns.
func toOutputItems(results []toolCallResult) []responses.ResponseInputItemUnionParam {
	items := make([]responses.ResponseInputItemUnionParam, 0, len(results))
	for _, r := range results {
		output := r.output
		if r.err != nil {
			// Feed the error back to the model rather than aborting —
			// it can often recover (retry with different args, fall
			// back to another tool, ask a clarifying question).
			output = fmt.Sprintf(`{"error": %q}`, r.err.Error())
		}
		items = append(items, responses.ResponseInputItemParamOfFunctionCallOutput(r.call.CallID, output))
	}
	return items
}
