package agent

import (
	"fmt"

	"github.com/openai/openai-go/v3/responses"
)

// IncompleteResponseError is returned when a response terminates with
// Status: incomplete (e.g. it hit max_output_tokens or was content-
// filtered). Unlike Failed/Cancelled, an incomplete response usually
// still carries partial, potentially useful output — callers that want
// it can type-assert and pull Response.OutputText() (or agent.OutputText)
// off the embedded response rather than discarding it.
type IncompleteResponseError struct {
	Response *responses.Response
	Reason   string
}

func (e *IncompleteResponseError) Error() string {
	return fmt.Sprintf("agent: response incomplete: %s", e.Reason)
}

// checkStatus inspects a response's terminal status and returns an
// error for anything other than "completed". A nil Go error from
// Responses.New only covers transport/API-level failures — a response
// can come back with no Go error and still be failed, cancelled, or
// incomplete. Every run mode calls this right after receiving a
// response, before treating resp.Output as a trustworthy, complete turn.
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
