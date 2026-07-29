package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

// RunResult carries back the final response AND the full updated input-item history.
type RunResult struct {
	Response *responses.Response
	Items    []responses.ResponseInputItemUnionParam
}

// Run executes the agent loop in self-managed history mode.
func (c *Client) Run(
	ctx context.Context,
	items []responses.ResponseInputItemUnionParam,
	tools ToolSet,
	hooks *Hooks,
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

		resp, err := c.OAI.Responses.New(ctx, params)
		if err != nil {
			return RunResult{}, fmt.Errorf("agent: responses.New: %w", err)
		}
		if err := checkStatus(resp); err != nil {
			return RunResult{Response: resp, Items: items}, err
		}

		calls, echoItems := splitOutput(resp)
		items = append(items, echoItems...)

		if len(calls) == 0 {
			return RunResult{Response: resp, Items: items}, nil
		}

		for _, call := range calls {
			hooks.toolCall(call.Name, []byte(call.Arguments))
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

func splitOutput(resp *responses.Response) (calls []responses.ResponseFunctionToolCall, items []responses.ResponseInputItemUnionParam) {
	for _, item := range resp.Output {
		switch item.Type {
		case "function_call":
			call := item.AsFunctionCall()
			calls = append(calls, call)
			items = append(items, responses.ResponseInputItemParamOfFunctionCall(call.Arguments, call.CallID, call.Name))
		case "message":
			msg := item.AsMessage()
			items = append(items, responses.ResponseInputItemParamOfOutputMessage(msg.ToParam().Content, msg.ID, msg.Status))
		case "reasoning":
			reasoning := item.AsReasoning()
			items = append(items, responses.ResponseInputItemParamOfReasoning(reasoning.ID, reasoning.ToParam().Summary))
		}
	}
	return
}
