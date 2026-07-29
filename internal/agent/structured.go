package agent

import (
	"encoding/json"
	"fmt"

	"google.golang.org/genai"
)

// ResponseSchemaConfig returns GenAI GenerateContentConfig configured for structured JSON responses.
func ResponseSchemaConfig(schema *genai.Schema) *genai.GenerateContentConfig {
	return &genai.GenerateContentConfig{
		ResponseMIMEType: "application/json",
		ResponseSchema:   schema,
	}
}

// ParseStructuredResponse Unmarshals raw JSON response string into the target struct.
func ParseStructuredResponse[T any](jsonStr string) (*T, error) {
	var target T
	if err := json.Unmarshal([]byte(jsonStr), &target); err != nil {
		return nil, fmt.Errorf("agent: failed to unmarshal structured JSON response: %w", err)
	}
	return &target, nil
}
