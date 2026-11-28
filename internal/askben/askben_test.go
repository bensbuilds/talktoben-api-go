package askben

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveAppendsJSONL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ask-ben.jsonl")
	store, err := NewStore(path, "")
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}

	entry := Entry{
		ID:        "abc",
		CreatedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
		Question:  "What is your favorite movie?",
		Reply:     "I will have to ask the real Ben about that.",
	}
	if err := store.Save(context.Background(), entry); err != nil {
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
	if got.Question != entry.Question || got.ID != entry.ID {
		t.Fatalf("got %+v, want question/id from entry", got)
	}
}

func TestSaveRejectsEmptyQuestion(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "ask-ben.jsonl"), "")
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	err = store.Save(context.Background(), Entry{ID: "x", Question: "  "})
	if err == nil {
		t.Fatal("Save() succeeded, want error")
	}
}
