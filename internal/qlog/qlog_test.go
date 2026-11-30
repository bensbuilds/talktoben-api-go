package qlog

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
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

func TestNormalizeTable(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"  Hello,   WORLD!! ", "hello world"},
		{"It\u2019s a `x`", "its a x"},
		{"line\none\ttwo", "line one two"},
		{"Caf\u00e9 \u2014 2026?", "caf\u00e9 2026"},
	}
	for _, tt := range tests {
		if got := Normalize(tt.in); got != tt.want {
			t.Errorf("Normalize(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNewStoreDefaultsAndErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	s, err := NewStore(" ")
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	if want := filepath.Join("data", "chat-questions.jsonl"); s.Path() != want {
		t.Fatalf("Path() = %q, want %q", s.Path(), want)
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(filepath.Join(blocker, "sub", "q.jsonl")); err == nil {
		t.Fatal("NewStore() succeeded, want mkdir error")
	}
}

func TestSaveBehaviors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q.jsonl")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(Entry{ID: "1", Question: "   "}); err != nil {
		t.Fatalf("blank question should be ignored, got %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("blank question created a log file: %v", err)
	}
	if err := store.Save(Entry{Question: "What?"}); err == nil {
		t.Fatal("Save() without id succeeded")
	}
	if err := store.Save(Entry{ID: "2", Question: "  What? ", Audience: "acme"}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got Entry
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Question != "What?" || got.Norm != "what" || got.Audience != "acme" || got.CreatedAt.IsZero() {
		t.Fatalf("entry = %+v", got)
	}
}

func TestSaveOpenError(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "q.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	store.path = t.TempDir() // a directory cannot be opened for append
	err = store.Save(Entry{ID: "1", Question: "q"})
	if err == nil || !strings.Contains(err.Error(), "open qlog") {
		t.Fatalf("Save() error = %v", err)
	}
}

func TestSaveMarshalError(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "q.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	// time.Time cannot be encoded to JSON for years beyond 9999.
	err = store.Save(Entry{ID: "1", Question: "q", CreatedAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err == nil {
		t.Fatal("Save() succeeded, want marshal error")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }
func (failingWriter) Close() error              { return nil }

func TestSaveWriteError(t *testing.T) {
	prev := openAppend
	openAppend = func(string) (io.WriteCloser, error) { return failingWriter{}, nil }
	t.Cleanup(func() { openAppend = prev })

	store, err := NewStore(filepath.Join(t.TempDir(), "q.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	err = store.Save(Entry{ID: "1", Question: "q"})
	if err == nil || !strings.Contains(err.Error(), "write qlog") {
		t.Fatalf("Save() error = %v", err)
	}
}
