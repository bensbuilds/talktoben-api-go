package qlog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	got := Normalize("  What's your favorite color?! ")
	want := "whats your favorite color"
	if got != want {
		t.Fatalf("Normalize() = %q, want %q", got, want)
	}
}

func TestSaveAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat-questions.jsonl")
	store, err := NewStore(path)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	err = store.Save(Entry{
		ID:        "1",
		CreatedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Question:  "What are you looking for?",
	})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	var got Entry
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if got.Norm != "what are you looking for" {
		t.Fatalf("norm = %q", got.Norm)
	}
}
