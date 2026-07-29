package agent

import (
	"github.com/openai/openai-go/v3/responses"
)

// UserMessage constructs a ResponseInputItemUnionParam representing a user message.
func UserMessage(content string) responses.ResponseInputItemUnionParam {
	return responses.ResponseInputItemParamOfMessage(content, responses.EasyInputMessageRoleUser)
}

// DeveloperMessage constructs a ResponseInputItemUnionParam representing a developer/system message.
func DeveloperMessage(content string) responses.ResponseInputItemUnionParam {
	return responses.ResponseInputItemParamOfMessage(content, responses.EasyInputMessageRoleDeveloper)
}

// AssistantMessage constructs a ResponseInputItemUnionParam representing an assistant message.
func AssistantMessage(content string) responses.ResponseInputItemUnionParam {
	return responses.ResponseInputItemParamOfMessage(content, responses.EasyInputMessageRoleAssistant)
}

// StringPtr is a helper to return a pointer to string.
func StringPtr(s string) *string {
	return &s
}
