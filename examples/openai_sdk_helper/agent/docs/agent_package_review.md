# Agent Package — Code Review

**Reviewed:** `openai_sdk_helper/agent/`  
**Date:** 2026-07-19  
**Scope:** All source files in the package (12 files + test)

The package is a helper layer wrapping the OpenAI Go SDK's **Responses API** for building agentic
applications. Overall the design is sound — correct Responses API usage, good prompt-cache awareness
(stable `ToolSet` ordering, deterministic `required` sorting), clean separation of the three run
modes (`Run`, `RunChained`, `RunStreaming`), and solid terminal-status handling via `checkStatus` /
`IncompleteResponseError`. The issues below are grouped by severity.

---

## 🔴 Bugs / Correctness

### 1. `SchemaFor` silently returns `nil` on marshal/unmarshal error

**File:** `structured.go` — `SchemaFor[T]()`

```go
data, _ := json.Marshal(reflector.Reflect(v))
var out map[string]any
_ = json.Unmarshal(data, &out)
makeStrict(out)
return out
```

Both errors are discarded. If `json.Marshal` fails, `data` is `nil`; `json.Unmarshal` then sets
`out` to `nil`; `makeStrict(nil)` silently no-ops (all type-asserts on a nil map miss); and the
caller gets back a `nil` schema. Passing a `nil` schema to the API produces a confusing remote
validation error with no local context.

`SchemaFor` is always called at package init / agent construction time — never per-request — so a
`panic` is the correct response:

```go
data, err := json.Marshal(reflector.Reflect(v))
if err != nil {
    panic(fmt.Sprintf("agent.SchemaFor: marshal schema for %T: %v", v, err))
}
var out map[string]any
if err := json.Unmarshal(data, &out); err != nil {
    panic(fmt.Sprintf("agent.SchemaFor: unmarshal schema for %T: %v", v, err))
}
```

---

### 2. `NewToolSet` silently allows duplicate tool names

**File:** `tool.go` — `NewToolSet()`

```go
for _, t := range tools {
    ts.order = append(ts.order, t.Name)  // duplicate entry in order
    ts.byName[t.Name] = t               // last-write wins
}
```

If two tools share the same `Name`, `ts.order` accumulates both entries, so `params()` sends two
`ToolUnionParam` entries with the same name to the API. The API may reject this or silently pick
one. Meanwhile `lookup` always routes to the last registrant. The `order` slice becomes a lie about
the actual registered set.

Since this is init-time construction, a panic is appropriate:

```go
if _, exists := ts.byName[t.Name]; exists {
    panic(fmt.Sprintf("agent.NewToolSet: duplicate tool name %q", t.Name))
}
```

---

### 3. `Structured` silently drops `client.Instructions`

**File:** `structured.go` — `Structured[T]()`

`Run`, `RunChained`, and `RunStreaming` all pass `Instructions: openai.String(c.Instructions)`.
`Structured` does not. A caller who sets `client.Instructions = "You are an extraction assistant"`
has it silently ignored for every `Structured` call — an inconsistency with no documentation.

**Fix:** add to the params in `Structured`:

```go
Instructions: openai.String(c.Instructions),
```

---

## 🟡 Design / API Gaps

### 4. `Structured` only accepts a plain string — no multi-part or history input

**File:** `structured.go` — `Structured[T]()` signature

```go
func Structured[T any](ctx context.Context, c *Client, schemaName string, schema map[string]any, input string) (T, *responses.Response, error)
```

`Run` and `RunStreaming` accept `[]responses.ResponseInputItemUnionParam`, allowing multi-turn
history, image content, or injected developer messages. `Structured` only accepts a raw string.
Extraction workflows that need image content, a system-framed preamble, or a conversation history
alongside the extraction target must bypass this helper entirely and call the SDK directly.

Consider accepting `responses.ResponseNewParamsInputUnion` directly, or providing an overload that
takes `[]responses.ResponseInputItemUnionParam`.

---

### 5. `OnToolResult` hook receives empty `result` when the handler errors

**File:** `dispatch.go` — `fireHooks()` / `toOutputItems()`

When a tool handler returns an error, `r.output` is `""`. The hook receives `(name, "", err)`.
Meanwhile `toOutputItems` serializes `{"error": "..."}` and feeds *that* string to the model.
The hook observer never sees what the model actually received — making it impossible to log or
trace the exact error payload sent.

```go
// fireHooks today:
hooks.toolResult(r.call.Name, r.output, r.err)  // r.output is "" when r.err != nil
```

**Fix:** pass the serialized error JSON as the effective result when `err != nil`, or document the
discrepancy clearly.

---

### 6. `RunChained`: role of `prompt` arg when `previousResponseID != ""` is undocumented

**File:** `chained.go` — `RunChained()`

When `previousResponseID != ""`, `prompt` is sent as a plain string via `OfString`. When it is
`""`, `prompt` is wrapped as a `UserMessage` item list. Both are correct. But on continuation turns
inside the tool loop (where params are reconstructed with tool results), `prompt` plays no role at
all. A reader of the function signature `(previousResponseID string, prompt string, ...)` cannot
tell that `prompt` is strictly the user's first-turn message and is never re-sent on tool-call
iterations.

Add a doc comment clarifying:

```go
// prompt is the user's message for this turn. On tool-call continuation iterations
// the prompt is not re-sent; tool results are submitted instead automatically.
```

---

### 7. No hook or callback for "dispatching tools" state during streaming

**File:** `stream.go` / `hooks.go`

In a multi-turn streaming loop, the final answer turn produces `onDelta` callbacks. Intermediate
turns where the model only emits `function_call` items produce no deltas. There is no callback
signalling "entering tool execution" or "submitting tool results". A UI building a status indicator
cannot distinguish "model is thinking" from "tools are running".

**Suggested additions to `Hooks`:**

```go
OnTurnStart func(iteration int)   // fired at the top of each loop iteration
OnDispatch  func(names []string)  // fired just before dispatchAll, with tool names
```

---

### 8. `Tool.toParam()` hardcodes `Strict: true` — no escape hatch for hand-rolled schemas

**File:** `tool.go` — `toParam()`

```go
Strict: openai.Bool(true),
```

Strict mode requires `additionalProperties: false` at every object level and every property listed
in `required`. `SchemaFor` + `makeStrict` enforce this. But a caller who assigns a hand-crafted
`map[string]any` to `Tool.Schema` that doesn't satisfy these constraints gets a remote
schema-validation error with no local context.

Consider adding a `Strict bool` field to `Tool` (defaulting to `true`) so callers can opt out for
hand-rolled schemas, or add local schema-validation in `NewToolSet`.

---

### 9. `makeStrict` handles only `len(oneOf) == 2` — larger unions bypass strict enforcement

**File:** `structured.go` — `makeStrict()`

```go
if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) == 2 {
```

A `oneOf` with 3+ members is skipped by the nullable-flattening block and falls through to the
generic combiner loop which recurses but does **not** force `additionalProperties: false` or rebuild
`required` on the union members. For the current use case (plain Go structs with pointer
optionality — always a 2-member `oneOf`) this is fine. But the behaviour is undocumented — a
caller using a custom schema with a 3-member union gets a silently non-strict schema passed to
the API.

---

## 🟢 Minor / Quick Fixes

### 10. `go.mod` marks direct dependencies as `// indirect`

**File:** `go.mod`

```
github.com/invopop/jsonschema v0.14.0 // indirect
github.com/openai/openai-go/v3 v3.41.0 // indirect
```

Both are imported directly in `agent/*.go`. Run `go mod tidy` to correct the markers. Harmless
to compilation, but misrepresents the module's explicit surface area to tooling and readers.

---

### 11. `checkStatus` produces an empty error string when `resp.Error` is zero-valued

**File:** `status.go`

```go
case responses.ResponseStatusFailed:
    msg := resp.Error.Message
    code := string(resp.Error.Code)
    return fmt.Errorf("agent: response failed: %s (code: %s)", msg, code)
```

If `resp.Error` is the zero value, this renders `"agent: response failed:  (code: )"`. Add
fallback strings:

```go
if msg == "" { msg = "(no message)" }
if code == "" { code = "(no code)" }
```

---

### 12. `message.go` is missing an `AssistantMessage` helper

**File:** `message.go`

`UserMessage` and `DeveloperMessage` are provided. There is no `AssistantMessage` constructor.
Callers injecting few-shot assistant turns into self-managed history must reach into the `responses`
package directly, breaking the abstraction the package provides.

```go
// AssistantMessage constructs a ResponseInputItemUnionParam representing an assistant message.
func AssistantMessage(content string) responses.ResponseInputItemUnionParam {
    return responses.ResponseInputItemParamOfMessage(content, responses.EasyInputMessageRoleAssistant)
}
```

---

## Summary

| # | Severity | File | Issue |
|---|----------|------|-------|
| 1 | 🔴 Bug | `structured.go` | `SchemaFor` silently returns `nil` — errors swallowed |
| 2 | 🔴 Bug | `tool.go` | `NewToolSet` allows silent duplicate tool names |
| 3 | 🔴 Bug | `structured.go` | `Structured` ignores `client.Instructions` |
| 4 | 🟡 Gap | `structured.go` | `Structured` only accepts plain string input |
| 5 | 🟡 API | `dispatch.go` | `OnToolResult` receives `""` result when handler errors |
| 6 | 🟡 Docs | `chained.go` | Role of `prompt` in chained loop not documented |
| 7 | 🟡 UX | `stream.go` | No hook for "dispatching tools" state |
| 8 | 🟡 API | `tool.go` | `Strict: true` hardcoded — no escape hatch for hand-rolled schemas |
| 9 | 🟡 Docs | `structured.go` | 3+-member `oneOf` silently bypasses strict enforcement |
| 10 | 🟢 Tooling | `go.mod` | Direct deps marked `// indirect` — run `go mod tidy` |
| 11 | 🟢 Minor | `status.go` | Blank error string when `resp.Error` is zero-value |
| 12 | 🟢 Gap | `message.go` | No `AssistantMessage` convenience helper |

---

## What the Package Gets Right

- **Correct Responses API usage** — `previous_response_id` chaining, history echoing, `store: true`,
  and streaming event handling are all implemented correctly.

- **Prompt-cache stability** — `ToolSet` preserves insertion order; `makeStrict` sorts `required`
  deterministically. Both matter for cache-prefix matching across turns and the design intention is
  explicitly documented.

- **`splitOutput` echoes all output item types** — including `reasoning` items alongside
  `function_call` and `message` items. Echoing only function calls is a common mistake that silently
  drops model reasoning from history; this implementation avoids it.

- **Concurrent tool dispatch with deterministic result order** — `dispatchAll` uses indexed writes
  (`results[idx] = ...`), not channel appends, so result order is always original call order
  regardless of goroutine scheduling.

- **`IncompleteResponseError` carries the partial response** — returning a typed error that embeds
  the `*responses.Response` lets callers decide whether to use partial output rather than silently
  discarding it. This is the right design.

- **Hooks fire after all concurrent dispatch completes** — hook implementations need no
  synchronization, which is correctly documented in `hooks.go`.

- **Context cancellation is correctly threaded** — `ctx` propagates through `NewStreaming`,
  `Responses.New`, and all tool handler calls in all three run modes.
