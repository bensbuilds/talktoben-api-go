package chat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestStubCompleterStreamsAndFinishes(t *testing.T) {
	c := StubCompleter{Delay: time.Millisecond}
	ch, err := c.Complete(context.Background(), []Message{
		{Role: RoleUser, Content: "Tell me about your experience."},
	}, CompleteOptions{})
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
		t.Fatal("stream ended without a Done event")
	}
	if !strings.Contains(built.String(), "stub chat provider") {
		t.Fatalf("reply = %q, want a stub notice", built.String())
	}
}

func TestStubCompleterStopsOnCancel(t *testing.T) {
	c := StubCompleter{Delay: 50 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: "hello"}}, CompleteOptions{})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	cancel()
	sawErr := false
	for event := range ch {
		if event.Err != nil {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatal("expected a cancellation error on the stream")
	}
}

func TestStubCompleterDefaultDelay(t *testing.T) {
	// Delay 0 selects the 25ms default; cancel immediately so the test stays fast.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ch, err := StubCompleter{}.Complete(ctx, []Message{{Role: RoleUser, Content: "hi"}}, CompleteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var sawErr bool
	for ev := range ch {
		sawErr = sawErr || ev.Err != nil
	}
	if !sawErr {
		t.Fatal("expected cancellation error")
	}
}

func TestStubCompleterCancelWhileSendingToken(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := StubCompleter{Delay: time.Millisecond}.Complete(ctx, []Message{{Role: RoleUser, Content: "hi"}}, CompleteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Nobody is receiving, so the producer blocks sending the first token.
	time.Sleep(100 * time.Millisecond)
	cancel()
	ev := <-ch
	if !errors.Is(ev.Err, context.Canceled) {
		t.Fatalf("event = %+v, want context.Canceled", ev)
	}
}

func TestStubCompleterCancelWhileSendingDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	msgs := []Message{{Role: RoleUser, Content: "hi"}}
	ch, err := StubCompleter{Delay: time.Millisecond}.Complete(ctx, msgs, CompleteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Drain every token, then leave the final Done unread so the producer blocks on it.
	for range chunkWords(stubReply("hi", "")) {
		if ev := <-ch; ev.Token == "" {
			t.Fatalf("event = %+v, want a token", ev)
		}
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	ev := <-ch
	if !errors.Is(ev.Err, context.Canceled) {
		t.Fatalf("event = %+v, want context.Canceled", ev)
	}
}

func TestStubReply(t *testing.T) {
	tests := []struct {
		name, question, audience string
		contains, excludes       string
	}{
		{"blank question", "   ", "", `"your question"`, "Audience overlay"},
		{"audience", "Hi", " acme ", `"Hi"`, `Audience overlay "acme"`},
		{"long question truncated", strings.Repeat("x", 200), "", strings.Repeat("x", 117) + "...", strings.Repeat("x", 118)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stubReply(tt.question, tt.audience)
			if !strings.Contains(got, tt.contains) {
				t.Fatalf("reply %q missing %q", got, tt.contains)
			}
			if tt.name != "audience" && strings.Contains(got, tt.excludes) {
				t.Fatalf("reply %q should not contain %q", got, tt.excludes)
			}
		})
	}
}

func TestChunkWords(t *testing.T) {
	if got := chunkWords(" \t\n"); got != nil {
		t.Fatalf("chunkWords(blank) = %#v, want nil", got)
	}
	got := chunkWords("one  two\nthree")
	want := []string{"one", " two", " three"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("chunkWords() = %#v, want %#v", got, want)
	}
}
