package agent

import (
	"os"
)

// Config holds configuration parameters for Vertex AI Gemini agent execution.
type Config struct {
	Project  string
	Location string
	Model    string
}

// ConfigFromEnv retrieves Vertex AI settings from environment variables.
// Default model is set to "gemini-3.6-flash" if GEMINI_MODEL is not explicitly set.
func ConfigFromEnv() Config {
	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		model = "gemini-3.6-flash"
	}
	return Config{
		Project:  os.Getenv("GOOGLE_CLOUD_PROJECT"),
		Location: os.Getenv("GOOGLE_CLOUD_LOCATION"),
		Model:    model,
	}
}
