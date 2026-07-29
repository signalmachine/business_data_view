package agent

import (
	"strings"

	"github.com/openai/openai-go/v3/responses"
)

// OutputText returns a response's text output. Tries the SDK's own
// OutputText() helper first, and falls back to manually aggregating
// output_text content across message items if that returns empty.
// The content type to match is "output_text" — confirmed against a
// real bug fix; an earlier pass at this same fallback logic incorrectly
// matched "text" and silently matched nothing.
func OutputText(resp *responses.Response) string {
	if txt := resp.OutputText(); txt != "" {
		return txt
	}
	var sb strings.Builder
	for _, item := range resp.Output {
		if item.Type == "message" {
			for _, content := range item.Content {
				if content.Type == "output_text" && content.Text != "" {
					sb.WriteString(content.Text)
				}
			}
		}
	}
	return sb.String()
}
