package chat

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// StubCompleter streams a canned reply so the chat UI can be built
// without calling a model. Milestone 3 replaces this with OpenAI.
type StubCompleter struct {
	// Delay between tokens. Zero uses a short default. Tests can set a tiny value.
	Delay time.Duration
}

// Complete returns a channel that emits text chunks, then a Done event.
func (s StubCompleter) Complete(ctx context.Context, messages []Message, opts CompleteOptions) (<-chan StreamEvent, error) {
	question := LastUserText(messages)
	reply := stubReply(question, opts.Audience)
	chunks := chunkWords(reply)
	delay := s.Delay
	if delay == 0 {
		delay = 25 * time.Millisecond
	}

	out := make(chan StreamEvent)
	go func() {
		defer close(out)
		for _, chunk := range chunks {
			select {
			case <-ctx.Done():
				out <- StreamEvent{Err: ctx.Err()}
				return
			case <-time.After(delay):
			}
			select {
			case <-ctx.Done():
				out <- StreamEvent{Err: ctx.Err()}
				return
			case out <- StreamEvent{Token: chunk}:
			}
		}
		select {
		case <-ctx.Done():
			out <- StreamEvent{Err: ctx.Err()}
		case out <- StreamEvent{Done: true}:
		}
	}()
	return out, nil
}

func stubReply(question, audience string) string {
	q := strings.TrimSpace(question)
	if q == "" {
		q = "your question"
	}
	if runes := []rune(q); len(runes) > 120 {
		q = string(runes[:117]) + "..."
	}
	reply := fmt.Sprintf(
		"Thanks for asking about %q. This process is running the stub chat provider, so the reply is canned. Set OPENAI_API_KEY to use OpenAI with Benjamin's approved career notes. I will not invent employers, titles, or projects.",
		q,
	)
	if aud := strings.TrimSpace(audience); aud != "" {
		reply += fmt.Sprintf(" Audience overlay %q is set for this turn.", aud)
	}
	return reply
}

func chunkWords(text string) []string {
	fields := strings.FieldsFunc(text, unicode.IsSpace)
	if len(fields) == 0 {
		return nil
	}
	chunks := make([]string, 0, len(fields))
	for i, word := range fields {
		if i == 0 {
			chunks = append(chunks, word)
			continue
		}
		chunks = append(chunks, " "+word)
	}
	return chunks
}
