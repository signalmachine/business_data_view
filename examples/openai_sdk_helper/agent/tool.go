package agent

import (
	"context"
	"encoding/json"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

// ToolHandler receives the raw JSON arguments the model produced and
// returns the string fed back to the model as the tool result. Plain
// function type — no interface to implement. Handlers close over
// whatever dependencies they need (a DB handle, an HTTP client, an
// in-memory index) exactly like any other plain Go function.
//
// Convention for required scalar arguments: use pointer types (*int,
// *float64, *bool) in your args struct. A missing JSON field and an
// explicit zero value are indistinguishable on a bare float64 —
// {"a": 0} and {} unmarshal identically. Check for nil explicitly and
// return an error.
//
// Convention for optional arguments under strict mode: OpenAI's strict
// function calling requires every property to appear in the schema's
// "required" list — there's no such thing as an "optional" property
// under strict mode. Express optionality via a nullable pointer field
// (present in required, but typed to accept null) and branch on nil in
// the handler — do NOT use `omitempty` to drop a field from required;
// SchemaFor's makeStrict step (see structured.go) will put it back
// into required regardless, so the schema and the Go tag should agree.
type ToolHandler func(ctx context.Context, rawArgs json.RawMessage) (string, error)

type Tool struct {
	Name          string
	Description   string
	Schema        map[string]any // build with agent.SchemaFor[T](), see structured.go
	Handler       ToolHandler
	DisableStrict bool // If true, strict mode will be disabled for this tool. Defaults to false (strict mode enabled).
}

func (t Tool) toParam() responses.ToolUnionParam {
	strict := true
	if t.DisableStrict {
		strict = false
	}
	return responses.ToolUnionParam{
		OfFunction: &responses.FunctionToolParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  t.Schema,
			Strict:      openai.Bool(strict),
		},
	}
}

// ToolSet is a lookup table with a stable iteration order. Plain map
// iteration in Go is randomized, which would reorder the Tools array
// sent to the API on every call — harmless for correctness, but it
// defeats prompt-cache prefix matching turn over turn. Order is tracked
// explicitly so the same ToolSet always serializes the same way.
type ToolSet struct {
	order  []string
	byName map[string]Tool
}

// NewToolSet creates a new ToolSet preserving the registration order of tools.
// Panics if a duplicate tool name is registered.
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

// Lookup returns the tool with the given name if it exists in the ToolSet.
func (ts ToolSet) Lookup(name string) (Tool, bool) {
	t, ok := ts.byName[name]
	return t, ok
}
