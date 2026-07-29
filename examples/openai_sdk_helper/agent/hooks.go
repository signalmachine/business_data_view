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
