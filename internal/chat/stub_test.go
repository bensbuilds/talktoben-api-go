package chat

import (
	"context"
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
