package agent

import (
	"context"
	"fmt"
	"sync"

	"github.com/openai/openai-go/v3/responses"
)

type toolCallResult struct {
	call   responses.ResponseFunctionToolCall
	output string
	err    error
}

func dispatchAll(ctx context.Context, tools ToolSet, calls []responses.ResponseFunctionToolCall) []toolCallResult {
	results := make([]toolCallResult, len(calls))
	var wg sync.WaitGroup

	for i, call := range calls {
		wg.Add(1)
		go func(idx int, c responses.ResponseFunctionToolCall) {
			defer wg.Done()
			tool, ok := tools.Lookup(c.Name)
			if !ok {
				results[idx] = toolCallResult{
					call: c,
					err:  fmt.Errorf("tool %q not registered", c.Name),
				}
				return
			}
			out, err := tool.Handler(ctx, []byte(c.Arguments))
			results[idx] = toolCallResult{
				call:   c,
				output: out,
				err:    err,
			}
		}(i, call)
	}

	wg.Wait()
	return results
}

func toOutputItems(results []toolCallResult) []responses.ResponseInputItemUnionParam {
	items := make([]responses.ResponseInputItemUnionParam, 0, len(results))
	for _, r := range results {
		output := r.output
		if r.err != nil {
			output = fmt.Sprintf(`{"error": %q}`, r.err.Error())
		}
		items = append(items, responses.ResponseInputItemParamOfFunctionCallOutput(r.call.CallID, output))
	}
	return items
}
