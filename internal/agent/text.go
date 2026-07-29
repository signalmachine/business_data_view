package agent

import (
	"strings"

	"github.com/openai/openai-go/v3/responses"
)

// OutputText safely extracts all text outputs from a response turn.
func OutputText(resp *responses.Response) string {
	if resp == nil {
		return ""
	}
	var sb strings.Builder
	for _, item := range resp.Output {
		if item.Type == "message" {
			msg := item.AsMessage()
			for _, c := range msg.Content {
				if c.Type == "text" {
					sb.WriteString(c.Text)
				}
			}
		}
	}
	return sb.String()
}
