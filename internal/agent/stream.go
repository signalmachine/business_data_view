package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

// StreamHandlers defines event hooks for streaming execution turns.
type StreamHandlers struct {
	OnTextDelta func(delta string)
	Hooks       *Hooks
}

// RunStreaming executes the agent loop streaming text deltas and tool calls.
func (c *Client) RunStreaming(
	ctx context.Context,
	items []responses.ResponseInputItemUnionParam,
	tools ToolSet,
	handlers StreamHandlers,
) (RunResult, error) {
	max := c.maxIterations()

	for i := 0; i < max; i++ {
		params := responses.ResponseNewParams{
			Model: shared.ResponsesModel(c.Model),
			Input: responses.ResponseNewParamsInputUnion{OfInputItemList: items},
		}
		if c.Instructions != "" {
			params.Instructions = openai.String(c.Instructions)
		}
		if len(tools.order) > 0 {
			params.Tools = tools.params()
		}

		stream := c.OAI.Responses.NewStreaming(ctx, params)
		var finalResp *responses.Response

		for stream.Next() {
			event := stream.Current()
			switch event.Type {
			case "response.output_item.delta":
				if handlers.OnTextDelta != nil {
					handlers.OnTextDelta(event.Delta)
				}
			case "response.done":
				finalResp = &event.Response
			}
		}

		if err := stream.Err(); err != nil {
			return RunResult{}, fmt.Errorf("agent: streaming error: %w", err)
		}
		if finalResp == nil {
			return RunResult{}, fmt.Errorf("agent: stream closed without final response")
		}
		if err := checkStatus(finalResp); err != nil {
			return RunResult{Response: finalResp, Items: items}, err
		}

		calls, echoItems := splitOutput(finalResp)
		items = append(items, echoItems...)

		if len(calls) == 0 {
			return RunResult{Response: finalResp, Items: items}, nil
		}

		for _, call := range calls {
			handlers.Hooks.toolCall(call.Name, []byte(call.Arguments))
		}
		results := dispatchAll(ctx, tools, calls)
		for _, r := range results {
			output := r.output
			if r.err != nil {
				output = fmt.Sprintf(`{"error": %q}`, r.err.Error())
			}
			handlers.Hooks.toolResult(r.call.Name, output, r.err)
		}
		items = append(items, toOutputItems(results)...)
	}
	return RunResult{}, fmt.Errorf("agent: exceeded %d tool-call iterations", max)
}
