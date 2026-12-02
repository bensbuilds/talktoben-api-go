// Package ai holds Completer implementations that talk to model providers.
// The chat package owns the public Completer interface. This package keeps
// OpenAI-specific types out of the HTTP layer.
package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/chat"
)

const openAIRequestTimeout = 60 * time.Second

// OpenAICompleter streams replies from OpenAI Chat Completions.
type OpenAICompleter struct {
	client          openai.Client
	model           string
	source          ContentSource
	maxOutputTokens int64
	stream          streamFunc
}

// ContentSource returns the system prompt and audience overlays to use for
// the next reply. It is called per request, so reloaded content takes
// effect without a restart.
type ContentSource func() (systemPrompt string, audiences audience.Catalog)

type streamFunc func(ctx context.Context, params openai.ChatCompletionNewParams) chatStream

type chatStream interface {
	Next() bool
	Current() openai.ChatCompletionChunk
	Err() error
	Close() error
}

// OpenAIConfig configures the OpenAI completer.
type OpenAIConfig struct {
	APIKey          string
	Model           string
	Source          ContentSource
	MaxOutputTokens int64
}

// NewOpenAI builds a Completer backed by OpenAI.
func NewOpenAI(cfg OpenAIConfig) (*OpenAICompleter, error) {
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		return nil, errors.New("OPENAI_API_KEY is required")
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("OPENAI_MODEL is required")
	}
	if cfg.Source == nil {
		return nil, errors.New("content source is required")
	}
	if prompt, _ := cfg.Source(); strings.TrimSpace(prompt) == "" {
		return nil, errors.New("system prompt is required")
	}
	maxTokens := cfg.MaxOutputTokens
	if maxTokens <= 0 {
		return nil, errors.New("max output tokens must be positive")
	}

	client := openai.NewClient(option.WithAPIKey(key))
	c := &OpenAICompleter{
		client:          client,
		model:           model,
		source:          cfg.Source,
		maxOutputTokens: maxTokens,
	}
	c.stream = c.defaultStream
	return c, nil
}

func (c *OpenAICompleter) defaultStream(ctx context.Context, params openai.ChatCompletionNewParams) chatStream {
	return c.client.Chat.Completions.NewStreaming(ctx, params)
}

// Complete sends the grounded transcript to OpenAI and streams tokens.
func (c *OpenAICompleter) Complete(
	ctx context.Context,
	messages []chat.Message,
	opts chat.CompleteOptions,
) (<-chan chat.StreamEvent, error) {
	params, err := c.params(messages, opts.Audience)
	if err != nil {
		return nil, err
	}

	out := make(chan chat.StreamEvent)
	go func() {
		defer close(out)

		reqCtx, cancel := context.WithTimeout(ctx, openAIRequestTimeout)
		defer cancel()

		stream := c.stream(reqCtx, params)
		defer func() { _ = stream.Close() }()

		for stream.Next() {
			chunk := stream.Current()
			if len(chunk.Choices) == 0 {
				continue
			}
			text := chunk.Choices[0].Delta.Content
			if text == "" {
				continue
			}
			select {
			case <-reqCtx.Done():
				out <- chat.StreamEvent{Err: reqCtx.Err()}
				return
			case out <- chat.StreamEvent{Token: text}:
			}
		}
		if err := stream.Err(); err != nil {
			select {
			case <-reqCtx.Done():
				out <- chat.StreamEvent{Err: reqCtx.Err()}
			case out <- chat.StreamEvent{Err: fmt.Errorf("openai stream: %w", err)}:
			}
			return
		}
		select {
		case <-reqCtx.Done():
			out <- chat.StreamEvent{Err: reqCtx.Err()}
		case out <- chat.StreamEvent{Done: true}:
		}
	}()
	return out, nil
}

func (c *OpenAICompleter) params(messages []chat.Message, audienceID string) (openai.ChatCompletionNewParams, error) {
	prompt, audiences := c.source()
	if a, ok := audiences.Lookup(audienceID); ok {
		prompt = audience.WithGuidance(prompt, a)
	}
	// Do not set Temperature. gpt-4.1-mini and several newer models reject
	// any value other than the default and return HTTP 400.
	params := openai.ChatCompletionNewParams{
		Model:               c.model,
		MaxCompletionTokens: openai.Int(c.maxOutputTokens),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(prompt),
		},
	}
	for _, msg := range messages {
		switch msg.Role {
		case chat.RoleUser:
			params.Messages = append(params.Messages, openai.UserMessage(msg.Content))
		case chat.RoleAssistant:
			params.Messages = append(params.Messages, openai.AssistantMessage(msg.Content))
		default:
			return openai.ChatCompletionNewParams{}, fmt.Errorf("unsupported role %q", msg.Role)
		}
	}
	return params, nil
}

// PublicMessage returns a visitor-safe explanation for a provider error.
func PublicMessage(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "the model took too long to reply"
	}
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		if msg := strings.TrimSpace(apiErr.Message); msg != "" {
			return msg
		}
		if apiErr.StatusCode == httpStatusUnauthorized {
			return "the OpenAI API key was rejected"
		}
		if apiErr.StatusCode == httpStatusTooManyRequests {
			return "OpenAI rate limited the request; try again shortly"
		}
	}
	return ""
}

const (
	httpStatusUnauthorized    = 401
	httpStatusTooManyRequests = 429
)
