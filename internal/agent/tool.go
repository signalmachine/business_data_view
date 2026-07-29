package agent

import (
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

// NewFunctionTool wraps a Go function handler into a native ADK v2 tool.Tool.
func NewFunctionTool[TArgs, TResults any](
	name string,
	description string,
	fn func(ctx agent.Context, args TArgs) (TResults, error),
) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: description,
	}, fn)
}
