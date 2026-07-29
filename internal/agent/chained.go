package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

// RunChained executes the agent loop in server-chained history mode using PreviousResponseID.
func (c *Client) RunChained(
	ctx context.Context,
	input string,
	prevResponseID string,
	tools ToolSet,
	hooks *Hooks,
) (*responses.Response, error) {
	max := c.maxIterations()
	var currentPrevID = prevResponseID

	for i := 0; i < max; i++ {
		params := responses.ResponseNewParams{
			Model: shared.ResponsesModel(c.Model),
		}
		if c.Instructions != "" {
			params.Instructions = openai.String(c.Instructions)
		}
		if len(tools.order) > 0 {
			params.Tools = tools.params()
		}
		if currentPrevID != "" {
			params.PreviousResponseID = openai.String(currentPrevID)
		}

		if i == 0 && input != "" {
			params.Input = responses.ResponseNewParamsInputUnion{OfString: openai.String(input)}
		}

		resp, err := c.OAI.Responses.New(ctx, params)
		if err != nil {
			return nil, fmt.Errorf("agent: responses.New: %w", err)
		}
		if err := checkStatus(resp); err != nil {
			return resp, err
		}

		currentPrevID = resp.ID

		calls, _ := splitOutput(resp)
		if len(calls) == 0 {
			return resp, nil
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

		outItems := toOutputItems(results)
		toolParams := responses.ResponseNewParams{
			Model:              shared.ResponsesModel(c.Model),
			PreviousResponseID: openai.String(currentPrevID),
			Input:              responses.ResponseNewParamsInputUnion{OfInputItemList: outItems},
		}
		if c.Instructions != "" {
			toolParams.Instructions = openai.String(c.Instructions)
		}
		if len(tools.order) > 0 {
			toolParams.Tools = tools.params()
		}

		resp, err = c.OAI.Responses.New(ctx, toolParams)
		if err != nil {
			return nil, fmt.Errorf("agent: responses.New (tool output turn): %w", err)
		}
		if err := checkStatus(resp); err != nil {
			return resp, err
		}

		currentPrevID = resp.ID

		calls, _ = splitOutput(resp)
		if len(calls) == 0 {
			return resp, nil
		}
	}
	return nil, fmt.Errorf("agent: exceeded %d tool-call iterations", max)
}
