# OpenAI Go SDK — Reference Guide (via the `agent` Helper Package)

Self-contained reference for implementing agents in any application using the `agent` package designed in this conversation. Every application on this stack talks to the SDK **through** `agent` — this guide shows both the SDK concept and the package call that wraps it, so you're never guessing which layer to reach for.

Confidence markers throughout: **✅ Confirmed** (checked against `pkg.go.dev`, `api.md`, or working reference code), **⚠️ Verify** (plausible, not independently confirmed — check `api.md` for your pinned version before relying on it).

---

## 1. Overview

The Responses API (`/v1/responses`) is OpenAI's unified, stateful successor to Chat Completions/Assistants. Two ways to carry conversation state, both supported by `agent`:

- **Server-side** (`Store: true` + `PreviousResponseID`) — OpenAI holds history. Package: `Client.RunChained`.
- **Self-managed** (caller holds the full item array) — you persist it however you want. Package: `Client.Run`.

Neither is "more correct." `RunChained` is less code and gets near-guaranteed prompt-cache hits for free (reconstructs from OpenAI's canonical copy). `Run` gives you a durable, portable, application-owned copy — useful when you need your own audit trail, want to inspect/modify history, or don't want a hard dependency on OpenAI retaining your data.

---

## 2. Installation and Client Setup

```bash
go get github.com/openai/openai-go/v3
```

```go
import (
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"yourmodule/agent"
)

oai := openai.NewClient(option.WithAPIKey(apiKey)) // or reads OPENAI_API_KEY from env if omitted
client := agent.New(oai, "gpt-5-mini")
client.Instructions = "..."          // system/developer prompt, sent every call
client.MaxToolIterations = 8         // default; override per-agent if needed
```

✅ Client construction pattern confirmed against SDK README and working reference code. One `*agent.Client` per agent configuration (model/instructions/iteration budget) — construct more as needed rather than threading config through call sites.

---

## 3. Parameter Wrapping (`param.Opt[T]`)

The SDK uses value-type optional fields, not pointers. Wrap primitives with the top-level helpers:

```go
openai.String(s)  // param.Opt[string]
openai.Bool(b)     // param.Opt[bool]
openai.Int(i)      // param.Opt[int64]
openai.Float(f)    // param.Opt[float64]
```

✅ Confirmed, used throughout the SDK README and every piece of reference code seen. `agent` handles this internally for the fields it manages (`Instructions`, `Store`, etc.) — you only need these directly if you're reaching past `agent` into raw SDK types for something the package doesn't cover.

---

## 4. Making Requests — Do This Through `agent`, Not `Responses.New` Directly

Every application should call one of these four, not `client.OAI.Responses.New` raw — the package handles status checking, tool dispatch, and item bookkeeping that raw calls don't.

### Self-managed history

```go
items := []responses.ResponseInputItemUnionParam{agent.UserMessage("...")}
result, err := client.Run(ctx, items, tools, hooks)
// result.Response, result.Items (persist Items however your app does persistence)
```

### Server-side chained history

```go
result, err := client.RunChained(ctx, previousResponseID, "user prompt here", tools, hooks)
// result.Response, result.LastResponseID (persist just the ID string, or nothing)
```

### Streaming (self-managed only; see §9)

```go
result, err := client.RunStreaming(ctx, items, tools, hooks, func(delta string) { fmt.Print(delta) })
```

### Structured extraction (no tool loop, single turn)

```go
type Invoice struct { Total string `json:"total"`; Vendor string `json:"vendor"` }
var invoiceSchema = agent.SchemaFor[Invoice]() // computed once, package init

out, resp, err := agent.Structured[Invoice](ctx, client, "invoice", invoiceSchema, rawText)
// out is already the typed T — agent.Structured unmarshals internally via
// agent.OutputText(resp) before returning. Don't call OutputText yourself here.
```

For `Run`, `RunChained`, and `RunStreaming`, get response text via `agent.OutputText(resp)`, **not** `resp.OutputText()` directly — the package's helper has a confirmed content-type fallback (`output_text`, not `text`) that the raw SDK method can miss on some response shapes. This does **not** apply to `Structured` — it already handles text extraction internally and hands you a typed value, not a response you need to re-extract text from.

---

## 5. Tool Definition and Registration

```go
type args struct {
	Query string `json:"query" jsonschema_description:"..."`
	Limit *int   `json:"limit" jsonschema:"nullable" jsonschema_description:"max results; null for default"`
}
var argsSchema = agent.SchemaFor[args]() // once, at init

tool := agent.Tool{
	Name:        "lookup",
	Description: "...",
	Schema:      argsSchema,
	Handler: func(ctx context.Context, raw json.RawMessage) (string, error) {
		var a args
		if err := json.Unmarshal(raw, &a); err != nil { return "", err }
		limit := 5
		if a.Limit != nil { limit = *a.Limit }
		// ... do the work, return a string result
	},
}
tools := agent.NewToolSet(tool /*, more tools */)
```

### ✅ Strict-mode rules — non-negotiable, and easy to get subtly wrong

`agent.Tool.toParam()` always sets `Strict: true` + the schema has `additionalProperties: false` baked in via `SchemaFor`. Two consequences:

1. **Every property must appear in `required`** — there's no "optional property" concept under strict mode. `agent.SchemaFor`'s `makeStrict` step force-populates `required` from every property key regardless of Go struct tags like `omitempty`.
2. **Optionality is expressed by nullability, not omission** — a `*int` field alone does **not** make the schema nullable. ✅ Confirmed by reading `invopop/jsonschema` source: nullability requires an explicit `jsonschema:"nullable"` struct tag (`nullableFromJSONSchemaTags`). Without the tag, a pointer field becomes "required, no way to signal absence" — silently breaking the intended optional-argument pattern while your handler's `nil` check becomes dead code.
3. **No oneOf combinators for nullable fields** — OpenAI's strict-mode parameters API rejects `"oneOf"` at the property level. The compiler (`makeStrict`) automatically flattens any `oneOf` nullability options generated by the reflector into conforming type arrays (e.g. `type: ["integer", "null"]`).

**Convention: every optional tool argument needs both the pointer type AND the `nullable` tag.** Missing either one breaks it in a different way (missing pointer = can't detect absence in Go; missing tag = model can never send absence). We automatically normalize the resulting reflector structure to the type array format.

### ✅ Required-argument convention (distinct from optionality)

For **required** numeric/bool arguments, still use pointer types in the args struct and check for `nil` after unmarshal — a missing JSON field and an explicit zero are indistinguishable on a bare `float64` (`{"a": 0}` vs `{}` unmarshal identically). This is orthogonal to the nullable-schema question above; it's about detecting missing data in Go, not about what the model is allowed to omit.

---

## 6. Response Status — Check This Every Time

✅ **Critical, easy to miss:** a non-nil `*responses.Response` with no Go error does **not** mean the turn succeeded. `resp.Status` can be `failed`, `cancelled`, or `incomplete` (hit `max_output_tokens`, content filtered) with no Go-level error at all. `agent`'s `Run`/`RunChained`/`RunStreaming` all call this internally — you don't write it yourself, but you must handle what it can return.

`Run` (and equivalently `RunChained`/`RunStreaming`) returns the partially-populated result alongside the error on every status-check failure — not just for `Incomplete`. `result.Response` is set whenever `checkStatus` triggers the error, regardless of which of the three statuses caused it:

```go
result, err := client.Run(ctx, items, tools, hooks)
if err != nil {
	if result.Response != nil {
		partial := agent.OutputText(result.Response) // works for Failed/Cancelled too, not just Incomplete
	}
	return err
}
```

If you specifically need to distinguish _why_ it failed (e.g. retry on `Incomplete` but not on `Failed`), type-assert:

```go
var incomplete *agent.IncompleteResponseError
if errors.As(err, &incomplete) {
	// incomplete.Reason available here for finer-grained handling
}
```

But that assertion is only needed to distinguish the failure _kind_ — reaching `result.Response` for partial text doesn't require it.

---

## 7. Concurrency and Observability

Tool calls in a single turn dispatch **concurrently** inside `Run`/`RunChained`/`RunStreaming` — you don't write goroutines yourself. Results are collected into an index-ordered slice (never by append) so output order matches call order regardless of which goroutine finishes first — this matters for both model coherence and prompt-cache prefix stability.

Hooks fire in two passes, both sequential (no race, no synchronization needed in your callback):

```go
hooks := &agent.Hooks{
	OnToolCall:   func(name, args string) { /* fires before dispatch starts, in call order */ },
	OnToolResult: func(name, result string, err error) { /* fires after all calls finish, in call order */ },
}
```

`nil` hooks (or `nil` fields within `Hooks`) are silent — no behavior change if you don't need observability.

---

## 8. State Management Deep-Dive

### Chained mode (`RunChained`)

```go
result, err := client.RunChained(ctx, "", "first message", tools, hooks)
// next turn:
result2, err := client.RunChained(ctx, result.LastResponseID, "follow-up", tools, hooks)
```

✅ Rules, confirmed against working reference code:

1. `Store: true` is required — `agent.RunChained` sets this on every call automatically; without it the next call's `PreviousResponseID` fails with HTTP 400.
2. Always chain to the **last** response ID in a tool-calling sequence (the ID from the final iteration, not the first) — `RunChained` tracks this internally, but if you're ever reaching past the package into raw SDK calls, this is the easiest thing to get wrong.
3. Resetting: pass `""` as `previousResponseID` to start fresh.

### Self-managed mode (`Run`)

`RunResult.Items` is the full, growing input-item array. Persist it (or don't) entirely outside `agent` — the package has zero database dependency by design. A minimal Postgres persistence adapter, kept in your application, not the package:

```go
func saveRunItems(ctx context.Context, db DBTX, sessionID string, items []responses.ResponseInputItemUnionParam) error {
	b, _ := json.Marshal(items)
	_, err := db.Exec(ctx, `
		INSERT INTO agent_sessions (session_id, items, updated_at) VALUES ($1, $2, now())
		ON CONFLICT (session_id) DO UPDATE SET items = $2, updated_at = now()`, sessionID, b)
	return err
}
```

### Choosing Postgres vs SQLite vs nothing

Decision belongs to the application, not the package. Default to whatever your application's primary datastore already is (usually Postgres) unless you have a specific reason for something else — offline/embedded operation, an existing single-file-portable pattern, or no reliable network path to a central DB at write time.

---

## 9. Streaming

```go
result, err := client.RunStreaming(ctx, items, tools, hooks, func(delta string) {
	fmt.Print(delta) // or write to an SSE connection, websocket, etc.
})
```

✅ Internals, now well-confirmed (checked directly against `pkg.go.dev`):

```go
var resp *responses.Response
for stream.Next() {
	event := stream.Current()
	if event.Delta != "" {           // ✅ confirmed field, appears in official SDK reference examples
		onDelta(event.Delta)
	}
	if event.Type == "response.completed" {
		completed := event.AsResponseCompleted() // ✅ confirmed accessor: ResponseStreamEventUnion.AsResponseCompleted()
		resp = &completed.Response
		// Field name "Response" on ResponseCompletedEvent is very likely
		// correct given the naming pattern, but confirm before relying on it.
	}
}
if err := stream.Err(); err != nil { return err }
if resp == nil { return fmt.Errorf("stream ended without a response.completed event") }
```

`ResponseStreamEventUnion` carries roughly two dozen event types (content deltas, tool-call lifecycle, reasoning progress, file/web search progress) — the exact count varies between SDK versions as event coverage grows, so treat any specific number as a snapshot, not a guarantee. `RunStreaming` only consumes `Delta` and the completed event; if your application needs finer-grained progress (e.g. showing "searching files..."), you'd extend `RunStreaming`'s event loop to also branch on the other `As...()` accessors — check `api.md` for the current full list.

⚠️ Chained streaming (`RunChainedStreaming`) isn't in the current `agent` design — same event-loop mechanics as above, layered onto `RunChained`'s `PreviousResponseID` threading. Straightforward to add if needed; not written out here.

---

## 10. Structured Outputs

```go
type QueryResult struct {
	Answer     string   `json:"answer"`
	StepsTaken []string `json:"steps_taken"`
}
var resultSchema = agent.SchemaFor[QueryResult]() // once

out, resp, err := agent.Structured[QueryResult](ctx, client, "query_result", resultSchema, prompt)
```

Same strict-mode rules from §5 apply here — `SchemaFor` forces full `required`, nullable optional fields need the explicit tag.

---

## 11. Advanced: Context Management, Auditing, Cost Control

These are lower-frequency but real capabilities, confirmed directly against `openai-go`'s `api.md` and OpenAI's own docs. None of these are wrapped by `agent` yet — call them on `client.OAI` directly when needed.

### ✅ Automatic server-side compaction — the answer to unbounded self-managed history growth

Set on the request itself, no separate call:

```go
context_management with compact_threshold
```

When the rendered token count crosses the threshold, the server compacts and emits a compaction item in the output. For self-managed (`Run`) mode: append the compaction item like any other output item; you may then drop everything before the most recent compaction item from future requests, since it carries forward what's needed. For chained (`RunChained`) mode: do nothing extra — pass only the new input each turn as already designed; do not manually prune.

This is the mechanism to reach for before hand-rolling your own summarization/pruning logic for long-running `Run` conversations.

A separate manual endpoint also exists — ✅ confirmed in `api.md`: `client.Responses.Compact(ctx, responses.ResponseCompactParams) (*responses.CompactedResponse, error)`. Prefer the automatic `context_management` mechanism for the common case; reach for `Compact` only if you need to trigger compaction on your own schedule rather than at a token threshold.

### ✅ Input token counting

```go
tokenInfo, err := client.OAI.Responses.InputTokens.Count(ctx, responses.InputTokenCountParams{
	Model: openai.String("gpt-5-mini"),
	Input: responses.InputTokenCountParamsInputUnion{OfString: openai.String(longPrompt)},
})
```

Confirmed real, `POST /responses/input_tokens`. Useful for pre-flight cost/rate-limit budgeting before a large prompt or long tool-call chain.

### ✅ Auditing thread history via `InputItems.List`

```go
page, err := client.OAI.Responses.InputItems.List(ctx, responseID, responses.InputItemListParams{})
// page is *pagination.CursorPage[responses.ResponseItemUnion] — confirm iteration method
// (.Next()/.Current(), or check if a ListAutoPaging variant exists) against your pinned version
```

Relevant specifically for **chained (`RunChained`) mode**: this endpoint lets you recover a full, inspectable transcript for a given response ID after the fact, directly from OpenAI's servers — meaning chained mode doesn't have to mean "no audit trail," just "no _self-maintained_ audit trail." Worth using instead of switching to `Run` purely for audit purposes, if your application is otherwise a good fit for chained mode.

### ⚠️ Truncation control

```go
Truncation: responses.ResponseNewParamsTruncationAuto // exact Go identifier unconfirmed — check api.md
```

The underlying `"truncation": "auto"` API parameter is confirmed real (corroborated independently via third-party SDK issue tracking). Tells the server to drop oldest items automatically rather than hard-failing at HTTP 400 when context exceeds the model's window. Complementary to, not a replacement for, `context_management` compaction and your own pruning discipline.

### ⚠️ Reasoning effort (o-series / gpt-5 reasoning models)

```go
import "github.com/openai/openai-go/v3/shared"

Reasoning: shared.ReasoningParam{ Effort: shared.ReasoningEffortHigh }
```

Confirmed real, but **the valid value set is model-dependent, not one fixed enum** — some models accept `minimal, low, medium, high`; newer models accept `none, low, medium, high, xhigh, max`. Don't hardcode assumptions about which levels a given model accepts; check that model's specific documentation.

---

## 12. Quick-Reference: SDK Concept → Package Call

| You want to...                                                      | Use                                                                                                                |
| ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| Start/continue a self-managed conversation with tools               | `client.Run(ctx, items, tools, hooks)`                                                                             |
| Start/continue a server-chained conversation with tools             | `client.RunChained(ctx, previousID, prompt, tools, hooks)`                                                         |
| Stream a self-managed conversation                                  | `client.RunStreaming(ctx, items, tools, hooks, onDelta)`                                                           |
| Get a typed value back, no tool loop                                | `agent.Structured[T](ctx, client, name, schema, input)` — result already typed, no separate text extraction needed |
| Build a tool                                                        | `agent.Tool{...}` + `agent.NewToolSet(...)`                                                                        |
| Generate a schema (tool args or structured output)                  | `agent.SchemaFor[T]()`                                                                                             |
| Build a plain user/developer message item                           | `agent.UserMessage(s)` / `agent.DeveloperMessage(s)`                                                               |
| Get response text reliably (`Run`/`RunChained`/`RunStreaming` only) | `agent.OutputText(resp)` — not `resp.OutputText()` directly                                                        |
| Recover partial text on a status-check error                        | `result.Response != nil` after any `Run`/`RunChained` error — not `Incomplete`-only                                |
| Distinguish _why_ a status-check failed                             | `errors.As(err, &incomplete)` with `var incomplete *agent.IncompleteResponseError` declared first                  |
| Persist history                                                     | Your application's code, not `agent` — see §8                                                                      |
| Compact a growing conversation                                      | `context_management`/`compact_threshold` on the raw request (§11) — not yet wrapped                                |
| Audit a chained conversation's full history                         | `client.OAI.Responses.InputItems.List(...)` (§11) — not yet wrapped                                                |

---

## 13. Open Items Before Production Use

Confirm these against `api.md` for your exact pinned SDK version:

1. `ResponseCompletedEvent`'s field name for the embedded response (very likely `Response`, unconfirmed)
2. `ResponseInputItemParamOfOutputMessage`'s full trailing argument list beyond `content`/`id`
3. Exact Go constant name for `Truncation: auto`
4. Whether `InputItems.List`'s returned `CursorPage` needs a distinct `ListAutoPaging`-style call for iteration, or exposes `.Next()`/`.Current()` directly
5. Whether reasoning-model output items (`type: "reasoning"`) need a dedicated round-trip case in `agent`'s internal `splitOutput`, if your application uses o-series/gpt-5 reasoning variants
6. The exact current count and names of `ResponseStreamEventUnion`'s event types, if your application needs to handle streaming events beyond text deltas and turn completion
