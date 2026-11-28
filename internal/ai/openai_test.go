package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/openai/openai-go/v3"

	"talktoben.ai/services/api/internal/chat"
)

func TestNewOpenAIRequiresKeyModelAndPrompt(t *testing.T) {
	_, err := NewOpenAI(OpenAIConfig{})
	if err == nil {
		t.Fatal("NewOpenAI() succeeded, want an error")
	}
}

func TestParamsBuildsSystemAndAlternatingMessages(t *testing.T) {
	c := &OpenAICompleter{
		model:           "gpt-4.1-mini",
		systemPrompt:    "Stay grounded.",
		maxOutputTokens: 256,
	}
	params, err := c.params([]chat.Message{
		{Role: chat.RoleUser, Content: "What have you built?"},
		{Role: chat.RoleAssistant, Content: "TalkToBen."},
		{Role: chat.RoleUser, Content: "Tell me more."},
	}, "")
	if err != nil {
		t.Fatalf("params() error = %v", err)
	}
	if params.Model != "gpt-4.1-mini" {
		t.Fatalf("Model = %q", params.Model)
	}
	if len(params.Messages) != 4 {
		t.Fatalf("got %d messages, want 4", len(params.Messages))
	}
	if params.Temperature.Valid() {
		t.Fatal("Temperature must be omitted; gpt-4.1-mini rejects non-default values")
	}
}

func TestPublicMessageUsesOpenAIMessage(t *testing.T) {
	err := fmt.Errorf("wrap: %w", &openai.Error{
		Message:    "Unsupported value: 'temperature'",
		StatusCode: 400,
	})
	if got := PublicMessage(err); got != "Unsupported value: 'temperature'" {
		t.Fatalf("PublicMessage() = %q", got)
	}
}

func TestCompleteStreamsTokensFromProvider(t *testing.T) {
	c := &OpenAICompleter{
		model:           "gpt-4.1-mini",
		systemPrompt:    "Stay grounded.",
		maxOutputTokens: 128,
		stream: func(context.Context, openai.ChatCompletionNewParams) chatStream {
			return &fakeStream{tokens: []string{"Hello", " world"}}
		},
	}
	ch, err := c.Complete(context.Background(), []chat.Message{
		{Role: chat.RoleUser, Content: "Hi"},
	}, chat.CompleteOptions{})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	var built strings.Builder
	done := false
	for event := range ch {
		if event.Err != nil {
			t.Fatalf("stream error: %v", event.Err)
		}
		if event.Done {
			done = true
			continue
		}
		built.WriteString(event.Token)
	}
	if !done {
		t.Fatal("missing done event")
	}
	if built.String() != "Hello world" {
		t.Fatalf("reply = %q", built.String())
	}
}

func TestCompleteSurfacesStreamErrors(t *testing.T) {
	c := &OpenAICompleter{
		model:           "gpt-4.1-mini",
		systemPrompt:    "Stay grounded.",
		maxOutputTokens: 128,
		stream: func(context.Context, openai.ChatCompletionNewParams) chatStream {
			return &fakeStream{err: errors.New("provider down")}
		},
	}
	ch, err := c.Complete(context.Background(), []chat.Message{
		{Role: chat.RoleUser, Content: "Hi"},
	}, chat.CompleteOptions{})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	sawErr := false
	for event := range ch {
		if event.Err != nil {
			sawErr = true
			if !strings.Contains(event.Err.Error(), "provider down") {
				t.Fatalf("error = %v", event.Err)
			}
		}
	}
	if !sawErr {
		t.Fatal("expected a stream error")
	}
}

type fakeStream struct {
	tokens []string
	err    error
	i      int
}

func (f *fakeStream) Next() bool {
	if f.err != nil || f.i >= len(f.tokens) {
		return false
	}
	f.i++
	return true
}

func (f *fakeStream) Current() openai.ChatCompletionChunk {
	text := f.tokens[f.i-1]
	return openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{{
			Delta: openai.ChatCompletionChunkChoiceDelta{Content: text},
		}},
	}
}

func (f *fakeStream) Err() error   { return f.err }
func (f *fakeStream) Close() error { return nil }
