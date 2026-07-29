package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

// ChainedResult contains the final Response and the LastResponseID for chaining future turns.
type ChainedResult struct {
	Response       *responses.Response
	LastResponseID string
}

// RunChained executes the agent loop in server-chained mode, relying on OpenAI to store history.
//
// NOTE: The prompt argument serves as the new user input for this call turn. If previousResponseID 
// is provided, the prompt is sent to append a new message to the existing chain; if previousResponseID 
// is empty, the prompt starts a new conversation chain. In both cases, the prompt is sent only on the 
// first API request of the call. Subsequent iterations of the internal tool execution loop automatically 
// submit tool results instead of the prompt.
func (c *Client) RunChained(
	ctx context.Context,
	previousResponseID string,
	prompt string,
	tools ToolSet,
	hooks *Hooks,
) (ChainedResult, error) {
	max := c.maxIterations()

	params := responses.ResponseNewParams{
		Model:        shared.ResponsesModel(c.Model),
		Instructions: openai.String(c.Instructions),
		Store:        openai.Bool(true),
		Tools:        tools.params(),
	}
	if previousResponseID != "" {
		params.PreviousResponseID = openai.String(previousResponseID)
		params.Input = responses.ResponseNewParamsInputUnion{OfString: openai.String(prompt)}
	} else {
		params.Input = responses.ResponseNewParamsInputUnion{
			OfInputItemList: []responses.ResponseInputItemUnionParam{UserMessage(prompt)},
		}
	}

	currentID := previousResponseID

	for i := 0; i < max; i++ {
		resp, err := c.OAI.Responses.New(ctx, params)
		if err != nil {
			return ChainedResult{}, fmt.Errorf("agent: responses.New: %w", err)
		}
		currentID = resp.ID
		if err := checkStatus(resp); err != nil {
			return ChainedResult{Response: resp, LastResponseID: currentID}, err
		}

		var calls []responses.ResponseFunctionToolCall
		for _, item := range resp.Output {
			if item.Type == "function_call" {
				calls = append(calls, item.AsFunctionCall())
			}
		}

		if len(calls) == 0 {
			return ChainedResult{Response: resp, LastResponseID: currentID}, nil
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

		params = responses.ResponseNewParams{
			Model:              shared.ResponsesModel(c.Model),
			Instructions:       openai.String(c.Instructions),
			Store:              openai.Bool(true),
			Tools:              tools.params(),
			PreviousResponseID: openai.String(currentID),
			Input:              responses.ResponseNewParamsInputUnion{OfInputItemList: toOutputItems(results)},
		}
	}
	return ChainedResult{}, fmt.Errorf("agent: exceeded %d tool-call iterations", max)
}
