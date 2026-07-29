package agent

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

// Agent wraps an ADK v2 agent instance and runner runtime engine.
type Agent struct {
	client       *Client
	instructions string
	tools        []tool.Tool
	adkAgent     agent.Agent
	adkRunner    *runner.Runner
}

// New creates a new ADK v2 Agent initialized with Client and system instructions.
func New(client *Client, instructions string) (*Agent, error) {
	if client == nil || client.model == nil {
		return nil, fmt.Errorf("agent: client is uninitialized")
	}

	a := &Agent{
		client:       client,
		instructions: instructions,
		tools:        make([]tool.Tool, 0),
	}

	if err := a.rebuildRunner(); err != nil {
		return nil, err
	}

	return a, nil
}

// SetInstructions updates system instructions and rebuilds the ADK agent engine.
func (a *Agent) SetInstructions(instructions string) error {
	a.instructions = instructions
	return a.rebuildRunner()
}

// AddTool appends an ADK tool.Tool definition and rebuilds the ADK agent engine.
func (a *Agent) AddTool(t tool.Tool) error {
	if t != nil {
		a.tools = append(a.tools, t)
	}
	return a.rebuildRunner()
}

func (a *Agent) rebuildRunner() error {
	adkAg, err := llmagent.New(llmagent.Config{
		Name:        "CorporateAuditor",
		Description: "Expert corporate accounting auditor agent",
		Instruction: a.instructions,
		Model:       a.client.model,
		Tools:       a.tools,
	})
	if err != nil {
		return fmt.Errorf("agent: failed to construct LLMAgent: %w", err)
	}

	r, err := runner.NewInMemory("business_data_view_agent", adkAg)
	if err != nil {
		return fmt.Errorf("agent: failed to construct Runner: %w", err)
	}

	a.adkAgent = adkAg
	a.adkRunner = r
	return nil
}

// Run executes a prompt using the official ADK v2 runner runtime.
func (a *Agent) Run(ctx context.Context, prompt string) (string, error) {
	if a.adkRunner == nil {
		return "", fmt.Errorf("agent: runner is uninitialized")
	}

	userMsg := &genai.Content{
		Role: "user",
		Parts: []*genai.Part{
			{Text: prompt},
		},
	}

	var buf strings.Builder
	for ev, err := range a.adkRunner.Run(ctx, "user-default", "session-default", userMsg, agent.RunConfig{}) {
		if err != nil {
			return "", fmt.Errorf("agent: runner execution failed: %w", err)
		}
		if ev != nil && ev.Content != nil {
			for _, part := range ev.Content.Parts {
				if part.Text != "" {
					buf.WriteString(part.Text)
				}
			}
		}
	}

	return strings.TrimSpace(buf.String()), nil
}
