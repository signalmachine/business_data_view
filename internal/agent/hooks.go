package agent

import "encoding/json"

// Hooks defines optional callbacks invoked sequentially during tool execution.
type Hooks struct {
	OnToolCall   func(name string, args json.RawMessage)
	OnToolResult func(name string, result string, err error)
}

func (h *Hooks) toolCall(name string, args json.RawMessage) {
	if h != nil && h.OnToolCall != nil {
		h.OnToolCall(name, args)
	}
}

func (h *Hooks) toolResult(name string, result string, err error) {
	if h != nil && h.OnToolResult != nil {
		h.OnToolResult(name, result, err)
	}
}
