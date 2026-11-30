// Package qlog appends visitor chat questions to a local JSONL file so
// Ben can review traffic and derive FAQs without storing full transcripts.
package qlog

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Entry is one user turn received by POST /api/chat.
type Entry struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Question  string    `json:"question"`
	Norm      string    `json:"norm"`
	Audience  string    `json:"audience,omitempty"`
}

// Store appends chat questions to a JSONL file.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore creates the log directory if needed.
func NewStore(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = filepath.Join("data", "chat-questions.jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("qlog dir: %w", err)
	}
	return &Store{path: path}, nil
}

// Path returns the JSONL path.
func (s *Store) Path() string {
	return s.path
}

// Save appends one question. Empty questions are ignored.
func (s *Store) Save(entry Entry) error {
	question := strings.TrimSpace(entry.Question)
	if question == "" {
		return nil
	}
	if entry.ID == "" {
		return fmt.Errorf("id is required")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	entry.Question = question
	entry.Norm = Normalize(question)

	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := openAppend(s.path)
	if err != nil {
		return fmt.Errorf("open qlog: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("write qlog: %w", err)
	}
	return nil
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}\s]+`)

// Normalize lowercases, strips punctuation, and collapses whitespace so
// near-duplicate questions can be counted together.
func Normalize(question string) string {
	s := strings.ToLower(strings.TrimSpace(question))
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\'', '’', '`':
			return -1
		default:
			return r
		}
	}, s)
	s = nonWord.ReplaceAllString(s, " ")
	fields := strings.FieldsFunc(s, unicode.IsSpace)
	return strings.Join(fields, " ")
}

// openAppend opens the JSONL log for appending. Tests replace it to inject write failures.
var openAppend = func(path string) (io.WriteCloser, error) {
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
}
