// Package chat owns the conversation request model and the Completer
// boundary that later milestones will satisfy with a real model client.
// The HTTP handler stays in the server package.
package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// MaxMessages is the longest transcript the API will accept for one turn.
	MaxMessages = 40
	// MaxMessageRunes is the longest single message.
	MaxMessageRunes = 4000
	// MaxTotalRunes is the longest total of all message contents in one request.
	MaxTotalRunes = 24_000
)

// Role identifies who wrote a message.
type Role string

// Message roles accepted in a chat transcript.
const (
	// RoleUser marks a visitor message.
	RoleUser Role = "user"
	// RoleAssistant marks a prior assistant reply.
	RoleAssistant Role = "assistant"
)

// Message is one turn in the browser-held transcript.
type Message struct {
	Role    Role   `json:"role"`
	Content string `json:"content"`
}

// Request is the body of POST /api/chat.
type Request struct {
	Messages []Message `json:"messages"`
	// Audience is an optional recruiter/company overlay id (e.g. "example").
	// Unknown or empty values use the default grounding.
	Audience string `json:"audience,omitempty"`
}

// CompleteOptions carries per-request Completer settings.
type CompleteOptions struct {
	Audience string
}

// TokenEvent is one streamed fragment of the assistant reply.
type TokenEvent struct {
	Text string `json:"text"`
}

// ErrorEvent is a mid-stream failure after headers have already been sent.
type ErrorEvent struct {
	Error string `json:"error"`
}

// Completer produces an assistant reply for a validated transcript.
// Milestone 2 ships a stub. Milestone 3 replaces it with OpenAI.
type Completer interface {
	Complete(ctx context.Context, messages []Message, opts CompleteOptions) (<-chan StreamEvent, error)
}

// StreamEvent is one item on a Completer channel.
type StreamEvent struct {
	Token string
	Err   error
	Done  bool
}

// Validate checks a chat request before any streaming starts.
func Validate(req Request) error {
	if aud := strings.TrimSpace(req.Audience); aud != "" {
		if len(aud) > 64 {
			return errors.New("audience is too long")
		}
		for _, r := range aud {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return errors.New("audience must be a lowercase slug")
			}
		}
		if aud[0] < 'a' || aud[0] > 'z' {
			return errors.New("audience must start with a letter")
		}
	}
	if len(req.Messages) == 0 {
		return errors.New("messages is required")
	}
	if len(req.Messages) > MaxMessages {
		return fmt.Errorf("at most %d messages are allowed", MaxMessages)
	}
	total := 0
	for i, msg := range req.Messages {
		if msg.Role != RoleUser && msg.Role != RoleAssistant {
			return fmt.Errorf("messages[%d]: role must be user or assistant", i)
		}
		content := strings.TrimSpace(msg.Content)
		if content == "" {
			return fmt.Errorf("messages[%d]: content is empty", i)
		}
		n := utf8.RuneCountInString(content)
		if n > MaxMessageRunes {
			return fmt.Errorf("messages[%d]: content exceeds %d characters", i, MaxMessageRunes)
		}
		total += n
		if i > 0 && req.Messages[i-1].Role == msg.Role {
			return fmt.Errorf("messages[%d]: roles must alternate", i)
		}
	}
	if total > MaxTotalRunes {
		return fmt.Errorf("conversation exceeds %d characters", MaxTotalRunes)
	}
	if req.Messages[0].Role != RoleUser {
		return errors.New("the first message must be from the user")
	}
	if req.Messages[len(req.Messages)-1].Role != RoleUser {
		return errors.New("the last message must be from the user")
	}
	return nil
}

// LastUserText returns the trimmed content of the final user message.
func LastUserText(messages []Message) string {
	if len(messages) == 0 {
		return ""
	}
	return strings.TrimSpace(messages[len(messages)-1].Content)
}
