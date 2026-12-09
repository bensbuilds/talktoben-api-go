// Package askben records visitor questions that TalkToBen could not answer
// from the approved notes, so Benjamin can review them later.
package askben

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Entry is one forwarded visitor question.
type Entry struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Question  string    `json:"question"`
	Reply     string    `json:"reply,omitempty"`
}

// Store persists Ask Ben submissions.
type Store struct {
	path       string
	webhookURL string
	client     *http.Client
	mu         sync.Mutex
}

// NewStore writes JSONL to path and optionally POSTs each entry to webhookURL.
func NewStore(path, webhookURL string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = filepath.Join("data", "ask-ben.jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("askben log dir: %w", err)
	}
	return &Store{
		path:       path,
		webhookURL: strings.TrimSpace(webhookURL),
		client:     &http.Client{Timeout: 8 * time.Second},
	}, nil
}

// Save appends the entry to the log file and notifies the webhook when set.
func (s *Store) Save(ctx context.Context, entry Entry) error {
	if entry.ID == "" {
		return fmt.Errorf("id is required")
	}
	if strings.TrimSpace(entry.Question) == "" {
		return fmt.Errorf("question is required")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}

	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := openAppend(s.path)
	if err != nil {
		return fmt.Errorf("open askben log: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("write askben log: %w", err)
	}

	if s.webhookURL != "" {
		// Persist first; notify is best-effort so a down webhook still leaves a log.
		if err := s.postWebhook(ctx, entry); err != nil {
			return &NotifyError{Err: err, Entry: entry}
		}
	}
	return nil
}

// NotifyError means the entry was written to disk but the webhook failed.
type NotifyError struct {
	Err   error
	Entry Entry
}

// Error describes the webhook failure after the entry was saved.
func (e *NotifyError) Error() string {
	return fmt.Sprintf("askben webhook: %v", e.Err)
}

// Unwrap returns the webhook error.
func (e *NotifyError) Unwrap() error {
	return e.Err
}

// Path returns the JSONL log path.
func (s *Store) Path() string {
	return s.path
}

func (s *Store) postWebhook(ctx context.Context, entry Entry) error {
	body, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	return nil
}

// openAppend opens the JSONL log for appending. Tests replace it to inject write failures.
var openAppend = func(path string) (io.WriteCloser, error) {
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
}
