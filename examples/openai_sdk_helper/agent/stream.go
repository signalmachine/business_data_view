package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

// RunStreaming runs the self-managed history loop, streaming text output back to the caller in real-time.
func (c *Client) RunStreaming(
	ctx context.Context,
	items []responses.ResponseInputItemUnionParam,
	tools ToolSet,
	hooks *Hooks,
	onDelta func(string),
) (RunResult, error) {
	max := c.maxIterations()

	for i := 0; i < max; i++ {
		stream := c.OAI.Responses.NewStreaming(ctx, responses.ResponseNewParams{
			Model:        shared.ResponsesModel(c.Model),
			Instructions: openai.String(c.Instructions),
			Input:        responses.ResponseNewParamsInputUnion{OfInputItemList: items},
			Tools:        tools.params(),
		})

		var resp responses.Response
		var hasResp bool

		for stream.Next() {
			event := stream.Current()
			if event.Delta != "" {
				onDelta(event.Delta)
			}
			if event.Type == "response.completed" {
				resp = event.Response
				hasResp = true
			}
		}
		if err := stream.Err(); err != nil {
			return RunResult{}, fmt.Errorf("agent: streaming: %w", err)
		}
		if !hasResp {
			return RunResult{}, fmt.Errorf("agent: stream ended without a response.completed event")
		}
		if err := checkStatus(&resp); err != nil {
			return RunResult{Response: &resp, Items: items}, err
		}

		calls, echoItems := splitOutput(&resp)
		items = append(items, echoItems...)

		if len(calls) == 0 {
			return RunResult{Response: &resp, Items: items}, nil
		}

		for _, call := range calls {
			hooks.toolCall(call.Name, call.Arguments)
		}
		results := dispatchAll(ctx, tools, calls)
		for _, r := range results {
			output := r.output
			if r.err != nil {
				output = fmt.Sprintf(`{"error": %q}`, r.err.Error())
			}
			hooks.toolResult(r.call.Name, output, r.err)
		}
		items = append(items, toOutputItems(results)...)
	}
	return RunResult{}, fmt.Errorf("agent: exceeded %d tool-call iterations", max)
}
