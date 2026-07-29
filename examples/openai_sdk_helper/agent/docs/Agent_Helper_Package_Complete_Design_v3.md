## What changed from v2

1. **New: response status checking.** A response can come back with no Go error and still be `failed`, `cancelled`, or `incomplete` — the reference code catches this and mine didn't. Added `checkStatus`, called after every `Responses.New`/stream completion in all three run modes.
2. **Hooks now fire sequentially after `wg.Wait()`, not from inside each goroutine.** Removes the "guard your own hooks with a mutex" caveat entirely — concurrency is preserved, hook implementations just never race.
3. **Strict-mode schema correction.** OpenAI's strict function calling requires every property to appear in `required` — optionality is expressed via nullable types, not omission. `SchemaFor` now force-populates `required` from `properties` rather than relying on the reflector's default (which follows `omitempty`, not strict-mode rules).
4. **Confirmed fixes adopted directly, no more "verify this" caveats:** `ResponseInputItemParamOfMessage`/`ResponseInputItemParamOfFunctionCallOutput` constructors replace my earlier struct literals; `output_text` (not `text`) is the correct content-type string, now baked into a new `OutputText` helper.

---

## `client.go`

```go
package agent

import "github.com/openai/openai-go/v3"

// Client wraps the OpenAI client with the defaults an agent run needs.
// Plain struct — construct as many as you need for different agents
// with different models, instructions, or iteration budgets.
type Client struct {
	OAI   openai.Client
	Model string

	// Instructions is the system/developer prompt sent with every call.
	// For per-call variation, construct a second *Client rather than
	// threading an instructions param through every call site.
	Instructions string

	// MaxToolIterations caps how many request/dispatch cycles a single
	// Run/RunChained/RunStreaming call can take before giving up.
	// Zero or negative means "use the default" (8).
	MaxToolIterations int
}

func New(oai openai.Client, model string) *Client {
	return &Client{OAI: oai, Model: model, MaxToolIterations: 8}
}

func (c *Client) maxIterations() int {
	if c.MaxToolIterations <= 0 {
		return 8
	}
	return c.MaxToolIterations
}
```

---

## `status.go` — new

```go
package agent

import "fmt"

import "github.com/openai/openai-go/v3/responses"

// IncompleteResponseError is returned when a response terminates with
// Status: incomplete (e.g. it hit max_output_tokens or was content-
// filtered). Unlike Failed/Cancelled, an incomplete response usually
// still carries partial, potentially useful output — callers that want
// it can type-assert and pull Response.OutputText() (or agent.OutputText)
// off the embedded response rather than discarding it.
type IncompleteResponseError struct {
	Response *responses.Response
	Reason   string
}

func (e *IncompleteResponseError) Error() string {
	return fmt.Sprintf("agent: response incomplete: %s", e.Reason)
}

// checkStatus inspects a response's terminal status and returns an
// error for anything other than "completed". A nil Go error from
// Responses.New only covers transport/API-level failures — a response
// can come back with no Go error and still be failed, cancelled, or
// incomplete. Every run mode calls this right after receiving a
// response, before treating resp.Output as a trustworthy, complete turn.
func checkStatus(resp *responses.Response) error {
	switch resp.Status {
	case responses.ResponseStatusFailed:
		msg, code := "", ""
		if resp.Error != nil {
			msg, code = resp.Error.Message, string(resp.Error.Code)
		}
		return fmt.Errorf("agent: response failed: %s (code: %s)", msg, code)
	case responses.ResponseStatusCancelled:
		return fmt.Errorf("agent: response was cancelled")
	case responses.ResponseStatusIncomplete:
		reason := ""
		if resp.IncompleteDetails != nil {
			reason = resp.IncompleteDetails.Reason
		}
		return &IncompleteResponseError{Response: resp, Reason: reason}
	}
	return nil
}
```

I added nil-guards on `resp.Error`/`resp.IncompleteDetails` that the reference code doesn't have — worth confirming whether those are ever nil-safe-to-dereference-directly in your pinned version, but guarding costs nothing and prevents a nil-pointer panic if they're pointer-typed and unset in some edge case.

---

## `tool.go`

```go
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
	Name        string
	Description string
	Schema      map[string]any // build with agent.SchemaFor[T](), see structured.go
	Handler     ToolHandler
}

func (t Tool) toParam() responses.ToolUnionParam {
	return responses.ToolUnionParam{
		OfFunction: &responses.FunctionToolParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  t.Schema,
			Strict:      openai.Bool(true),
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

func NewToolSet(tools ...Tool) ToolSet {
	ts := ToolSet{byName: make(map[string]Tool, len(tools))}
	for _, t := range tools {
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

func (ts ToolSet) lookup(name string) (Tool, bool) {
	t, ok := ts.byName[name]
	return t, ok
}
```

`functionCallOutputItem` from v2 is gone — now that `responses.ResponseInputItemParamOfFunctionCallOutput` is confirmed working, the one-line wrapper added nothing and just moved the call site further from where it's used. `dispatch.go` calls the SDK constructor directly.

---

## `message.go`

```go
package agent

import "github.com/openai/openai-go/v3/responses"

// UserMessage and DeveloperMessage build single input items using the
// SDK's own constructors — confirmed working against real code, no
// longer a struct-literal reconstruction.
func UserMessage(content string) responses.ResponseInputItemUnionParam {
	return responses.ResponseInputItemParamOfMessage(content, responses.EasyInputMessageRoleUser)
}

func DeveloperMessage(content string) responses.ResponseInputItemUnionParam {
	return responses.ResponseInputItemParamOfMessage(content, responses.EasyInputMessageRoleDeveloper)
}
```

---

## `hooks.go`

```go
package agent

// Hooks are optional observability callbacks. Nil hooks (or a nil field
// within Hooks) means silent — no behavior change for callers that
// don't need visibility into the loop.
//
// Tool calls dispatch concurrently, but hooks always fire sequentially
// afterward, in original call order (see dispatch.go) — hook
// implementations never need their own synchronization regardless of
// how many calls ran in parallel.
type Hooks struct {
	OnToolCall   func(name, args string)
	OnToolResult func(name, result string, err error)
}

func (h *Hooks) toolCall(name, args string) {
	if h != nil && h.OnToolCall != nil {
		h.OnToolCall(name, args)
	}
}

func (h *Hooks) toolResult(name, result string, err error) {
	if h != nil && h.OnToolResult != nil {
		h.OnToolResult(name, result, err)
	}
}
```

---

## `dispatch.go`

```go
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
			tool, ok := tools.lookup(c.Name)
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

// fireHooks reports results sequentially, in original call order, only
// after every goroutine in dispatchAll has finished. This is why Hooks
// implementations never need to worry about concurrent invocation even
// though dispatch itself is concurrent.
func fireHooks(results []toolCallResult, hooks *Hooks) {
	for _, r := range results {
		hooks.toolCall(r.call.Name, r.call.Arguments)
		hooks.toolResult(r.call.Name, r.output, r.err)
	}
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
```

---

## `text.go` — new

```go
package agent

import (
	"strings"

	"github.com/openai/openai-go/v3/responses"
)

// OutputText returns a response's text output. Tries the SDK's own
// OutputText() helper first, and falls back to manually aggregating
// output_text content across message items if that returns empty.
// The content type to match is "output_text" — confirmed against a
// real bug fix; an earlier pass at this same fallback logic incorrectly
// matched "text" and silently matched nothing.
func OutputText(resp *responses.Response) string {
	if txt := resp.OutputText(); txt != "" {
		return txt
	}
	var sb strings.Builder
	for _, item := range resp.Output {
		if item.Type == "message" {
			for _, content := range item.Content {
				if content.Type == "output_text" && content.Text != "" {
					sb.WriteString(content.Text)
				}
			}
		}
	}
	return sb.String()
}
```

---

## `run.go` — self-managed mode

```go
package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

// RunResult carries back the final response AND the full updated input-
// item history. This package never persists it — where and how you
// store it (or whether you store it at all) is the caller's decision.
type RunResult struct {
	Response *responses.Response
	Items    []responses.ResponseInputItemUnionParam
}

func (c *Client) Run(
	ctx context.Context,
	items []responses.ResponseInputItemUnionParam,
	tools ToolSet,
	hooks *Hooks,
) (RunResult, error) {
	max := c.maxIterations()

	for i := 0; i < max; i++ {
		resp, err := c.OAI.Responses.New(ctx, responses.ResponseNewParams{
			Model:        c.Model,
			Instructions: openai.String(c.Instructions),
			Input:        responses.ResponseNewParamsInputUnion{OfInputItemList: items},
			Tools:        tools.params(),
		})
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

		results := dispatchAll(ctx, tools, calls)
		fireHooks(results, hooks)
		items = append(items, toOutputItems(results)...)
	}
	return RunResult{}, fmt.Errorf("agent: exceeded %d tool-call iterations", max)
}

// splitOutput walks a response's output items, returning the function
// calls needing dispatch AND every item — calls and messages alike, in
// API order, never re-sorted — that must be echoed into input history.
// Echoing only function_call items would silently drop any text the
// model produced alongside a tool call in the same turn.
func splitOutput(resp *responses.Response) (calls []responses.ResponseFunctionToolCall, items []responses.ResponseInputItemUnionParam) {
	for _, item := range resp.Output {
		switch item.Type {
		case "function_call":
			call := item.AsFunctionCall()
			calls = append(calls, call)
			items = append(items, responses.ResponseInputItemParamOfFunctionCall(call.Arguments, call.CallID, call.Name))
		case "message":
			msg := item.AsMessage()
			items = append(items, responses.ResponseInputItemParamOfOutputMessage(msg.ToParam().Content, msg.ID))
			// Verify the full trailing argument list of OfOutputMessage
			// against your pinned SDK version.
		}
		// Reasoning-model turns also emit "reasoning" items — echo
		// those back the same way once confirmed, if using o-series/
		// gpt-5 reasoning variants.
	}
	return
}
```

---

## `chained.go` — server-side state mode

```go
package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

type ChainedResult struct {
	Response       *responses.Response
	LastResponseID string
}

func (c *Client) RunChained(
	ctx context.Context,
	previousResponseID string,
	prompt string,
	tools ToolSet,
	hooks *Hooks,
) (ChainedResult, error) {
	max := c.maxIterations()

	params := responses.ResponseNewParams{
		Model:        c.Model,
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

		results := dispatchAll(ctx, tools, calls)
		fireHooks(results, hooks)

		params = responses.ResponseNewParams{
			Model:              c.Model,
			Instructions:       openai.String(c.Instructions),
			Store:              openai.Bool(true),
			Tools:              tools.params(),
			PreviousResponseID: openai.String(currentID),
			Input:              responses.ResponseNewParamsInputUnion{OfInputItemList: toOutputItems(results)},
		}
	}
	return ChainedResult{}, fmt.Errorf("agent: exceeded %d tool-call iterations", max)
}
```

---

## `stream.go`

```go
package agent

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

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
			Model:        c.Model,
			Instructions: openai.String(c.Instructions),
			Input:        responses.ResponseNewParamsInputUnion{OfInputItemList: items},
			Tools:        tools.params(),
		})

		var resp *responses.Response
		for stream.Next() {
			event := stream.Current()
			if event.Delta != "" {
				onDelta(event.Delta)
			}
			if event.Type == "response.completed" {
				resp = &event.Response
				// Verify this field name against your pinned SDK
				// version's stream event union.
			}
		}
		if err := stream.Err(); err != nil {
			return RunResult{}, fmt.Errorf("agent: streaming: %w", err)
		}
		if resp == nil {
			return RunResult{}, fmt.Errorf("agent: stream ended without a response.completed event")
		}
		if err := checkStatus(resp); err != nil {
			return RunResult{Response: resp, Items: items}, err
		}

		calls, echoItems := splitOutput(resp)
		items = append(items, echoItems...)

		if len(calls) == 0 {
			return RunResult{Response: resp, Items: items}, nil
		}

		results := dispatchAll(ctx, tools, calls)
		fireHooks(results, hooks)
		items = append(items, toOutputItems(results)...)
	}
	return RunResult{}, fmt.Errorf("agent: exceeded %d tool-call iterations", max)
}
```

---

## `structured.go`

```go
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/invopop/jsonschema"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

// SchemaFor generates a strict-mode-compliant JSON schema for T. Used
// for BOTH tool-parameter schemas (Tool.Schema) and Structured() output
// schemas — one function, two call sites.
//
// Call once per type at package init / agent construction time, not
// per request — the schema for a given T never changes at runtime.
func SchemaFor[T any]() map[string]any {
	reflector := jsonschema.Reflector{AllowAdditionalProperties: false, DoNotReference: true}
	var v T
	data, _ := json.Marshal(reflector.Reflect(v))
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	makeStrict(out)
	return out
}

// makeStrict walks a JSON schema and forces every property at every
// object level into "required". OpenAI's strict function-calling mode
// requires this — there's no such thing as an optional property under
// strict mode; optionality is expressed by a nullable type instead
// (see Tool's doc comment for the Go-side convention). The reflector's
// default required-list follows Go's `omitempty` semantics, which is
// the wrong rule for strict mode, so this overrides it explicitly
// rather than relying on the library's default output.
//
// required is sorted for determinism — matters for prompt-cache prefix
// stability, same reasoning as ToolSet's ordering guarantee.
func makeStrict(schema map[string]any) {
	// 1. Flatten oneOf for nullable types:
	// OpenAI strict schemas do not permit "oneOf" at property level, so we must
	// convert oneOf nullable definitions generated by jsonschema into type arrays, e.g. ["integer", "null"].
	if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) == 2 {
		var nullIdx = -1
		var nonNullIdx = -1
		for idx, item := range oneOf {
			if m, ok := item.(map[string]any); ok {
				if m["type"] == "null" {
					nullIdx = idx
				} else {
					nonNullIdx = idx
				}
			}
		}
		if nullIdx != -1 && nonNullIdx != -1 {
			nonNullSchema := oneOf[nonNullIdx].(map[string]any)
			for k, v := range nonNullSchema {
				schema[k] = v
			}
			origType := nonNullSchema["type"]
			schema["type"] = []any{origType, "null"}
			delete(schema, "oneOf")
		}
	}

	// Force additionalProperties to false for strict mode correctness
	if _, ok := schema["properties"]; ok {
		schema["additionalProperties"] = false
	}

	if props, ok := schema["properties"].(map[string]any); ok {
		required := make([]string, 0, len(props))
		for name, val := range props {
			required = append(required, name)
			if sub, ok := val.(map[string]any); ok {
				makeStrict(sub)
			}
		}
		sort.Strings(required)
		schema["required"] = required
	}

	if items, ok := schema["items"].(map[string]any); ok {
		makeStrict(items)
	}

	for _, key := range []string{"oneOf", "anyOf", "allOf"} {
		if comb, ok := schema[key].([]any); ok {
			for _, item := range comb {
				if sub, ok := item.(map[string]any); ok {
					makeStrict(sub)
				}
			}
		}
	}
}

// Structured runs a single-turn request constrained to a JSON schema
// and unmarshals the result into T. No tool loop — for extraction-style
// calls where you want a typed value back, not an agentic run.
func Structured[T any](ctx context.Context, c *Client, schemaName string, schema map[string]any, input string) (T, *responses.Response, error) {
	var zero T
	resp, err := c.OAI.Responses.New(ctx, responses.ResponseNewParams{
		Model: c.Model,
		Input: responses.ResponseNewParamsInputUnion{OfString: openai.String(input)},
		Text: responses.ResponseTextConfigParam{
			Format: responses.ResponseFormatTextConfigParamOfJSONSchema(schemaName, schema),
		},
	})
	if err != nil {
		return zero, nil, fmt.Errorf("agent: structured request: %w", err)
	}
	if err := checkStatus(resp); err != nil {
		return zero, resp, err
	}
	var out T
	if err := json.Unmarshal([]byte(OutputText(resp)), &out); err != nil {
		return zero, resp, fmt.Errorf("agent: unmarshal structured output: %w", err)
	}
	return out, resp, nil
}
```

---

## Worked example — updated for strict-mode optional args

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"

	"yourmodule/agent"
)

// Limit has no `omitempty` — SchemaFor's makeStrict puts every property
// in "required" regardless, so the tag no longer controls that. The
// pointer type is what signals "nullable" to the model; the handler
// branches on nil for the actual default.
type lookupArgs struct {
	Query string `json:"query" jsonschema_description:"search term"`
	Limit *int   `json:"limit" jsonschema_description:"max results; pass null for the default of 5"`
}

var lookupSchema = agent.SchemaFor[lookupArgs]() // computed once

func lookupTool(search func(query string, limit int) ([]string, error)) agent.Tool {
	return agent.Tool{
		Name:        "lookup",
		Description: "Search for records matching a query",
		Schema:      lookupSchema,
		Handler: func(ctx context.Context, raw json.RawMessage) (string, error) {
			var a lookupArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return "", fmt.Errorf("bad arguments: %w", err)
			}
			limit := 5
			if a.Limit != nil {
				limit = *a.Limit
			}
			results, err := search(a.Query, limit)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(results)
			return string(b), nil
		},
	}
}

func main() {
	ctx := context.Background()
	oai := openai.NewClient()
	client := agent.New(oai, openai.ChatModelGPT5_2)
	client.Instructions = "You help users search a dataset and summarize what you find."

	tools := agent.NewToolSet(lookupTool(myAppSearchFunction))

	hooks := &agent.Hooks{
		OnToolCall:   func(name, args string) { fmt.Printf("-> %s(%s)\n", name, args) },
		OnToolResult: func(name, result string, err error) { fmt.Printf("<- %s: %v\n", name, err) },
	}

	// Mode A: self-managed.
	items := []responses.ResponseInputItemUnionParam{agent.UserMessage("find anything about invoices")}
	result, err := client.Run(ctx, items, tools, hooks)
	if err != nil {
		var incomplete *agent.IncompleteResponseError
		if errors.As(err, &incomplete) {
			fmt.Println("partial answer:", agent.OutputText(incomplete.Response))
		}
		panic(err)
	}
	fmt.Println(agent.OutputText(result.Response))
	// persist result.Items however your application does persistence, or don't.

	// Mode B: chained.
	chained, err := client.RunChained(ctx, "", "find anything about invoices", tools, hooks)
	if err != nil {
		panic(err)
	}
	fmt.Println(agent.OutputText(chained.Response))
	// next turn: client.RunChained(ctx, chained.LastResponseID, "and what about receipts?", tools, hooks)
}

func myAppSearchFunction(query string, limit int) ([]string, error) { return nil, nil }
```

(add `"errors"` to imports for the `errors.As` line)

---

## Checklist to verify against your pinned SDK version

1. `responses.ResponseInputItemParamOfOutputMessage` — full parameter list beyond `content`/`id` (`run.go`)
2. Streaming event union's field name for the completed response (`event.Response`) and the event-type string (`stream.go`)
3. Whether reasoning-model output items need a round-trip case in `splitOutput`
4. Whether `resp.Error` / `resp.IncompleteDetails` are pointer types needing the nil guards in `status.go`, or value types where the guard is unnecessary
5. **[Resolved]** Whether the `invopop/jsonschema` reflector's pointer-field output is nullable by default, or needs an explicit schema tweak to combine with `makeStrict`'s required-list override. (Resolved: requires both the pointer type + `jsonschema:"nullable"` tag, and the schema walker must translate the resulting `"oneOf"` structure into a conforming type array `["type", "null"]` to avoid OpenAI parameter schema errors).

Confirmed working, no need to re-verify: `OfMessage`/`ResponseInputItemParamOfMessage`, `ResponseInputItemParamOfFunctionCallOutput`, `.AsFunctionCall()`/`.AsMessage()` field access, `output_text` as the content-type string, `Strict: true` + `additionalProperties: false` pairing, `Store`+`PreviousResponseID` chaining, `ResponseStatusFailed`/`Cancelled`/`Incomplete` as real status values.

## Important Note - Corrections to Agent Helper Package:
