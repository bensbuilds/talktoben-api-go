package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/chat"
)

type fakeStream struct {
	tokens []string
	err    error
	i      int
	calls  int
	// onNext runs at the start of every Next call (1-based call count).
	onNext func(call int)
	// chunks, when set, replaces tokens with raw provider chunks.
	chunks []openai.ChatCompletionChunk
}

func (f *fakeStream) Next() bool {
	f.calls++
	if f.onNext != nil {
		f.onNext(f.calls)
	}
	n := len(f.tokens)
	if f.chunks != nil {
		n = len(f.chunks)
	}
	if f.i >= n {
		return false
	}
	f.i++
	return true
}

func (f *fakeStream) Current() openai.ChatCompletionChunk {
	if f.chunks != nil {
		return f.chunks[f.i-1]
	}
	text := f.tokens[f.i-1]
	return openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{{
			Delta: openai.ChatCompletionChunkChoiceDelta{Content: text},
		}},
	}
}

func (f *fakeStream) Err() error   { return f.err }
func (f *fakeStream) Close() error { return nil }

func newTestCompleter(s *fakeStream) *OpenAICompleter {
	return &OpenAICompleter{
		model:           "gpt-4.1-mini",
		source:          fixedSource("Stay grounded.", audience.Catalog{}),
		maxOutputTokens: 128,
		stream:          func(context.Context, openai.ChatCompletionNewParams) chatStream { return s },
	}
}

func collect(ch <-chan chat.StreamEvent) (tokens string, done bool, errs []error) {
	var b strings.Builder
	for ev := range ch {
		switch {
		case ev.Err != nil:
			errs = append(errs, ev.Err)
		case ev.Done:
			done = true
		default:
			b.WriteString(ev.Token)
		}
	}
	return b.String(), done, errs
}

var userHi = []chat.Message{{Role: chat.RoleUser, Content: "Hi"}}

func TestNewOpenAIValidation(t *testing.T) {
	valid := OpenAIConfig{APIKey: " k ", Model: "m", Source: fixedSource("p", audience.Catalog{}), MaxOutputTokens: 10}
	tests := []struct {
		name   string
		mutate func(*OpenAIConfig)
		want   string
	}{
		{"key", func(c *OpenAIConfig) { c.APIKey = " " }, "OPENAI_API_KEY"},
		{"model", func(c *OpenAIConfig) { c.Model = "" }, "OPENAI_MODEL"},
		{"prompt", func(c *OpenAIConfig) { c.Source = fixedSource("", audience.Catalog{}) }, "system prompt"},
		{"source", func(c *OpenAIConfig) { c.Source = nil }, "content source"},
		{"tokens", func(c *OpenAIConfig) { c.MaxOutputTokens = 0 }, "max output tokens"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid
			tt.mutate(&cfg)
			_, err := NewOpenAI(cfg)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("NewOpenAI() error = %v, want containing %q", err, tt.want)
			}
		})
	}
	c, err := NewOpenAI(valid)
	if err != nil {
		t.Fatalf("NewOpenAI() error = %v", err)
	}
	if c.model != "m" || c.stream == nil {
		t.Fatalf("completer = %#v", c)
	}
}

func TestParamsBuildsSystemAndAlternatingMessages(t *testing.T) {
	c := &OpenAICompleter{
		model:           "gpt-4.1-mini",
		source:          fixedSource("Stay grounded.", audience.Catalog{}),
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

func TestParamsAudienceAndRoles(t *testing.T) {
	catalog, err := audience.LoadMap(map[string][]byte{"acme.json": []byte(
		`{"id":"acme","label":"L","company":"Acme","openingMessage":"Hi","guidance":"Focus on APIs."}`)})
	if err != nil {
		t.Fatal(err)
	}
	c := &OpenAICompleter{model: "m", source: fixedSource("base", catalog), maxOutputTokens: 1}

	system := func(p openai.ChatCompletionNewParams) string {
		return p.Messages[0].OfSystem.Content.OfString.Value
	}

	params, err := c.params(userHi, "acme")
	if err != nil {
		t.Fatalf("params() error = %v", err)
	}
	if got := system(params); !strings.Contains(got, "Focus on APIs.") {
		t.Fatalf("system prompt missing audience guidance: %q", got)
	}

	params, err = c.params(userHi, "unknown")
	if err != nil {
		t.Fatalf("params() error = %v", err)
	}
	if got := system(params); got != "base" {
		t.Fatalf("system prompt = %q, want base", got)
	}

	_, err = c.params([]chat.Message{{Role: "system", Content: "x"}}, "")
	if err == nil || !strings.Contains(err.Error(), "unsupported role") {
		t.Fatalf("params() error = %v, want unsupported role", err)
	}
}

func TestCompleteRejectsUnsupportedRole(t *testing.T) {
	c := newTestCompleter(&fakeStream{})
	if _, err := c.Complete(context.Background(), []chat.Message{{Role: "tool", Content: "x"}}, chat.CompleteOptions{}); err == nil {
		t.Fatal("Complete() succeeded, want error")
	}
}

func TestCompleteStreamsTokensFromProvider(t *testing.T) {
	ch, err := newTestCompleter(&fakeStream{tokens: []string{"Hello", " world"}}).
		Complete(context.Background(), userHi, chat.CompleteOptions{})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	got, done, errs := collect(ch)
	if len(errs) != 0 || !done || got != "Hello world" {
		t.Fatalf("got %q done=%v errs=%v", got, done, errs)
	}
}

func TestCompleteSurfacesStreamErrors(t *testing.T) {
	ch, err := newTestCompleter(&fakeStream{err: errors.New("provider down")}).
		Complete(context.Background(), userHi, chat.CompleteOptions{})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	_, done, errs := collect(ch)
	if done || len(errs) != 1 || !strings.Contains(errs[0].Error(), "provider down") {
		t.Fatalf("done=%v errs=%v", done, errs)
	}
}

func TestCompleteSkipsEmptyChunks(t *testing.T) {
	s := &fakeStream{chunks: []openai.ChatCompletionChunk{
		{},
		{Choices: []openai.ChatCompletionChunkChoice{{}}},
		{Choices: []openai.ChatCompletionChunkChoice{{Delta: openai.ChatCompletionChunkChoiceDelta{Content: "ok"}}}},
	}}
	ch, err := newTestCompleter(s).Complete(context.Background(), userHi, chat.CompleteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, done, errs := collect(ch)
	if got != "ok" || !done || len(errs) != 0 {
		t.Fatalf("got %q done=%v errs=%v", got, done, errs)
	}
}

func TestCompleteHonorsContextCancellation(t *testing.T) {
	tests := []struct {
		name string
		s    func(cancel context.CancelFunc) *fakeStream
	}{
		{"during token", func(cancel context.CancelFunc) *fakeStream {
			return &fakeStream{tokens: []string{"a"}, onNext: func(call int) {
				if call == 1 {
					cancel()
				}
			}}
		}},
		{"during stream error", func(cancel context.CancelFunc) *fakeStream {
			return &fakeStream{err: errors.New("boom"), onNext: func(int) { cancel() }}
		}},
		{"before done", func(cancel context.CancelFunc) *fakeStream {
			return &fakeStream{onNext: func(int) { cancel() }}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ch, err := newTestCompleter(tt.s(cancel)).Complete(ctx, userHi, chat.CompleteOptions{})
			if err != nil {
				t.Fatal(err)
			}
			// Let the producer reach its select with nobody receiving, so the
			// cancelled context is the only ready case.
			time.Sleep(100 * time.Millisecond)
			_, done, errs := collect(ch)
			if done || len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
				t.Fatalf("done=%v errs=%v, want a single context.Canceled", done, errs)
			}
		})
	}
}

func TestPublicMessage(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"deadline", fmt.Errorf("x: %w", context.DeadlineExceeded), "the model took too long to reply"},
		{"api message", fmt.Errorf("wrap: %w", &openai.Error{Message: " bad ", StatusCode: 400}), "bad"},
		{"unauthorized", &openai.Error{StatusCode: 401}, "the OpenAI API key was rejected"},
		{"rate limited", &openai.Error{StatusCode: 429}, "OpenAI rate limited the request; try again shortly"},
		{"other status", &openai.Error{StatusCode: 500}, ""},
		{"plain error", errors.New("nope"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PublicMessage(tt.err); got != tt.want {
				t.Fatalf("PublicMessage() = %q, want %q", got, tt.want)
			}
		})
	}
}

// fakeOpenAI serves a canned response for any request.
func fakeOpenAI(t *testing.T, status int, contentType, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func completerAgainst(t *testing.T, srv *httptest.Server) *OpenAICompleter {
	t.Helper()
	c, err := NewOpenAI(OpenAIConfig{APIKey: "k", Model: "m", Source: fixedSource("p", audience.Catalog{}), MaxOutputTokens: 5})
	if err != nil {
		t.Fatal(err)
	}
	c.client = openai.NewClient(option.WithAPIKey("k"), option.WithBaseURL(srv.URL), option.WithMaxRetries(0))
	return c
}

func TestDefaultStreamAgainstFakeOpenAI(t *testing.T) {
	chunk := func(s string) string {
		return `data: {"id":"1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"` + s + `"}}]}` + "\n\n"
	}
	srv := fakeOpenAI(t, http.StatusOK, "text/event-stream", chunk("Hel")+chunk("lo")+"data: [DONE]\n\n")

	ch, err := completerAgainst(t, srv).Complete(context.Background(), userHi, chat.CompleteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, done, errs := collect(ch)
	if got != "Hello" || !done || len(errs) != 0 {
		t.Fatalf("got %q done=%v errs=%v", got, done, errs)
	}
}

func TestDefaultStreamProviderError(t *testing.T) {
	srv := fakeOpenAI(t, http.StatusUnauthorized, "application/json", `{"error":{"message":"","type":"invalid_request_error"}}`)
	ch, err := completerAgainst(t, srv).Complete(context.Background(), userHi, chat.CompleteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, _, errs := collect(ch)
	if len(errs) != 1 {
		t.Fatalf("errs = %v, want 1", errs)
	}
	if msg := PublicMessage(errs[0]); msg == "" {
		t.Fatalf("PublicMessage(%v) is empty, want a visitor-safe message", errs[0])
	}
}

// fixedSource returns a ContentSource that always serves the same prompt and catalog.
func fixedSource(prompt string, catalog audience.Catalog) ContentSource {
	return func() (string, audience.Catalog) { return prompt, catalog }
}
