package agent

import (
	"context"
	"fmt"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/genai"
)

// Client manages connection and interaction with Vertex AI Gemini model via ADK v2.
type Client struct {
	model model.LLM
	cfg   Config
}

// NewClient initializes a new ADK v2 Client for Vertex AI.
func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Project == "" || cfg.Location == "" {
		return nil, fmt.Errorf("agent: missing GOOGLE_CLOUD_PROJECT or GOOGLE_CLOUD_LOCATION")
	}

	m, err := gemini.NewModel(ctx, cfg.Model, &genai.ClientConfig{
		Backend:  genai.BackendVertexAI,
		Project:  cfg.Project,
		Location: cfg.Location,
	})
	if err != nil {
		return nil, fmt.Errorf("agent: failed to initialize Vertex AI Gemini model: %w", err)
	}

	return &Client{
		model: m,
		cfg:   cfg,
	}, nil
}

// Model returns the underlying model.LLM interface instance.
func (c *Client) Model() model.LLM {
	return c.model
}

// Config returns the Client's Config struct.
func (c *Client) Config() Config {
	return c.cfg
}
