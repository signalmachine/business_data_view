package agent

import (
	"context"
	"encoding/json"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

// ToolHandler receives raw JSON arguments from the model and returns the string result.
type ToolHandler func(ctx context.Context, rawArgs json.RawMessage) (string, error)

type Tool struct {
	Name          string
	Description   string
	Schema        map[string]any
	Handler       ToolHandler
	DisableStrict bool
}

func (t Tool) toParam() responses.ToolUnionParam {
	strict := !t.DisableStrict
	return responses.ToolUnionParam{
		OfFunction: &responses.FunctionToolParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  t.Schema,
			Strict:      openai.Bool(strict),
		},
	}
}

// ToolSet represents an ordered set of tools preserving registration order for prompt-cache stability.
type ToolSet struct {
	order  []string
	byName map[string]Tool
}

// NewToolSet constructs a ToolSet and panics if duplicate tool names are registered.
func NewToolSet(tools ...Tool) ToolSet {
	ts := ToolSet{byName: make(map[string]Tool, len(tools))}
	for _, t := range tools {
		if _, exists := ts.byName[t.Name]; exists {
			panic("agent.NewToolSet: duplicate tool name: " + t.Name)
		}
		ts.order = append(ts.order, t.Name)
		ts.byName[t.Name] = t
	}
	return ts
}

func (ts ToolSet) params() []responses.ToolUnionParam {
	out := make([]responses.ToolUnionParam, 0, len(ts.order))
	for _, name := range ts.order {
		out = append(out, ts.byName[name].toParam())
	}
	return out
}

func (ts ToolSet) Lookup(name string) (Tool, bool) {
	t, ok := ts.byName[name]
	return t, ok
}
