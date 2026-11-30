package askben

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestNewStoreDefaultsAndErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	s, err := NewStore("  ", " https://hook.invalid ")
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	if want := filepath.Join("data", "ask-ben.jsonl"); s.Path() != want {
		t.Fatalf("Path() = %q, want %q", s.Path(), want)
	}
	if s.webhookURL != "https://hook.invalid" {
		t.Fatalf("webhookURL = %q", s.webhookURL)
	}

	// A regular file where the log directory should be makes MkdirAll fail.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(filepath.Join(blocker, "sub", "log.jsonl"), ""); err == nil {
		t.Fatal("NewStore() succeeded, want mkdir error")
	}
}

func TestSaveValidationAndDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	store, err := NewStore(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(context.Background(), Entry{Question: "q"}); err == nil {
		t.Fatal("Save() without id succeeded")
	}
	if err := store.Save(context.Background(), Entry{ID: "1", Question: "q"}); err != nil {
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
	if got.CreatedAt.IsZero() {
		t.Fatal("CreatedAt was not defaulted")
	}
}

func TestSaveOpenError(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "log.jsonl"), "")
	if err != nil {
		t.Fatal(err)
	}
	// Point the log path at a directory so OpenFile fails.
	store.path = t.TempDir()
	err = store.Save(context.Background(), Entry{ID: "1", Question: "q"})
	if err == nil || !strings.Contains(err.Error(), "open askben log") {
		t.Fatalf("Save() error = %v", err)
	}
}

func TestSaveWebhook(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		closed     bool
		wantNotify bool
	}{
		{"ok", http.StatusNoContent, false, false},
		{"bad status", http.StatusInternalServerError, false, true},
		{"unreachable", 0, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hits int
			var posted Entry
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				if ct := r.Header.Get("Content-Type"); ct != "application/json" {
					t.Errorf("Content-Type = %q", ct)
				}
				_ = json.NewDecoder(r.Body).Decode(&posted)
				w.WriteHeader(tt.status)
			}))
			url := srv.URL
			if tt.closed {
				srv.Close()
			} else {
				defer srv.Close()
			}

			path := filepath.Join(t.TempDir(), "log.jsonl")
			store, err := NewStore(path, url)
			if err != nil {
				t.Fatal(err)
			}
			err = store.Save(context.Background(), Entry{ID: "w", Question: "hello?"})
			var ne *NotifyError
			switch {
			case tt.wantNotify:
				if !errors.As(err, &ne) {
					t.Fatalf("Save() error = %v, want *NotifyError", err)
				}
				if ne.Entry.ID != "w" || ne.Unwrap() == nil || !strings.HasPrefix(ne.Error(), "askben webhook: ") {
					t.Fatalf("NotifyError = %#v", ne)
				}
			case err != nil:
				t.Fatalf("Save() error = %v", err)
			default:
				if hits != 1 || posted.ID != "w" {
					t.Fatalf("hits=%d posted=%+v", hits, posted)
				}
			}
			// The entry is persisted even when the webhook fails.
			if raw, err := os.ReadFile(path); err != nil || !strings.Contains(string(raw), `"id":"w"`) {
				t.Fatalf("log = %q, err = %v", raw, err)
			}
		})
	}
}

func TestPostWebhookBadURL(t *testing.T) {
	store := &Store{webhookURL: "http://[::1", client: http.DefaultClient}
	if err := store.postWebhook(context.Background(), Entry{ID: "1"}); err == nil {
		t.Fatal("postWebhook() succeeded with invalid URL")
	}
}

func TestMarshalFailuresForOutOfRangeTime(t *testing.T) {
	// time.Time cannot be encoded to JSON for years beyond 9999.
	bad := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	store, err := NewStore(filepath.Join(t.TempDir(), "log.jsonl"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(context.Background(), Entry{ID: "1", Question: "q", CreatedAt: bad}); err == nil {
		t.Fatal("Save() succeeded, want marshal error")
	}
	if err := store.postWebhook(context.Background(), Entry{ID: "1", CreatedAt: bad}); err == nil {
		t.Fatal("postWebhook() succeeded, want marshal error")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }
func (failingWriter) Close() error              { return nil }

func TestSaveWriteError(t *testing.T) {
	prev := openAppend
	openAppend = func(string) (io.WriteCloser, error) { return failingWriter{}, nil }
	t.Cleanup(func() { openAppend = prev })

	store, err := NewStore(filepath.Join(t.TempDir(), "log.jsonl"), "")
	if err != nil {
		t.Fatal(err)
	}
	err = store.Save(context.Background(), Entry{ID: "1", Question: "q"})
	if err == nil || !strings.Contains(err.Error(), "write askben log") {
		t.Fatalf("Save() error = %v", err)
	}
}
