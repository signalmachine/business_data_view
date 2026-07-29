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

// New creates a new Client wrapper.
func New(oai openai.Client, model string) *Client {
	return &Client{OAI: oai, Model: model, MaxToolIterations: 8}
}

func (c *Client) maxIterations() int {
	if c.MaxToolIterations <= 0 {
		return 8
	}
	return c.MaxToolIterations
}
