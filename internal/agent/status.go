package agent

import (
	"fmt"

	"github.com/openai/openai-go/v3/responses"
)

// IncompleteResponseError is returned when a response terminates with
// Status: incomplete (e.g. it hit max_output_tokens or was content-filtered).
type IncompleteResponseError struct {
	Response *responses.Response
	Reason   string
}

func (e *IncompleteResponseError) Error() string {
	return fmt.Sprintf("agent: response incomplete: %s", e.Reason)
}

// checkStatus inspects a response's terminal status and returns an error for anything other than "completed".
func checkStatus(resp *responses.Response) error {
	switch resp.Status {
	case responses.ResponseStatusFailed:
		msg := resp.Error.Message
		if msg == "" {
			msg = "(no error message)"
		}
		code := string(resp.Error.Code)
		if code == "" {
			code = "unknown"
		}
		return fmt.Errorf("agent: response failed: %s (code: %s)", msg, code)
	case responses.ResponseStatusCancelled:
		return fmt.Errorf("agent: response was cancelled")
	case responses.ResponseStatusIncomplete:
		reason := resp.IncompleteDetails.Reason
		return &IncompleteResponseError{Response: resp, Reason: reason}
	}
	return nil
}
