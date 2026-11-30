package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"talktoben.ai/services/api/internal/askben"
	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/chat"
	"talktoben.ai/services/api/internal/content"
	"talktoben.ai/services/api/internal/qlog"
)

// syncBuffer is a goroutine-safe log sink.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitFor polls cond until it is true or the deadline passes.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

type completerFunc func(ctx context.Context, msgs []chat.Message, opts chat.CompleteOptions) (<-chan chat.StreamEvent, error)

func (f completerFunc) Complete(ctx context.Context, msgs []chat.Message, opts chat.CompleteOptions) (<-chan chat.StreamEvent, error) {
	return f(ctx, msgs, opts)
}

func eventsCompleter(events ...chat.StreamEvent) completerFunc {
	return func(context.Context, []chat.Message, chat.CompleteOptions) (<-chan chat.StreamEvent, error) {
		ch := make(chan chat.StreamEvent, len(events))
		for _, e := range events {
			ch <- e
		}
		close(ch)
		return ch, nil
	}
}

type fakeTranscriber struct {
	text     string
	err      error
	filename string
	audio    string
}

func (f *fakeTranscriber) Transcribe(_ context.Context, filename string, audio io.Reader) (string, error) {
	f.filename = filename
	b, _ := io.ReadAll(audio)
	f.audio = string(b)
	return f.text, f.err
}

type opts struct {
	completer   chat.Completer
	transcriber *fakeTranscriber
	askBen      *askben.Store
	questions   *qlog.Store
	logs        io.Writer
}

func newServer(t *testing.T, o opts) *Server {
	t.Helper()
	bundle := content.LoadForTest(t)
	var logs io.Writer = io.Discard
	if o.logs != nil {
		logs = o.logs
	}
	var tr interface {
		Transcribe(context.Context, string, io.Reader) (string, error)
	}
	if o.transcriber != nil {
		tr = o.transcriber
	}
	return New(
		slog.New(slog.NewTextHandler(logs, nil)),
		bundle.Profile,
		bundle.Audiences,
		"http://localhost:3000",
		o.completer,
		tr,
		o.askBen,
		o.questions,
	)
}

func postJSON(srv *Server, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

const oneQuestion = `{"messages":[{"role":"user","content":"Hello there"}]}`

func TestNewDefaults(t *testing.T) {
	s := New(nil, content.LoadForTest(t).Profile, audience.Catalog{}, "http://x", nil, nil, nil, nil)
	if s.log == nil {
		t.Fatal("log should default to slog.Default")
	}
	if _, ok := s.completer.(chat.StubCompleter); !ok {
		t.Fatalf("completer = %T, want StubCompleter", s.completer)
	}
}

func TestHeadAllowedOnGetRoutes(t *testing.T) {
	srv := newServer(t, opts{})
	req := httptest.NewRequest(http.MethodHead, "/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d", rec.Code)
	}
}

func TestRecoverTurnsPanicIntoJSON500(t *testing.T) {
	logs := &syncBuffer{}
	srv := newServer(t, opts{logs: logs, completer: completerFunc(
		func(context.Context, []chat.Message, chat.CompleteOptions) (<-chan chat.StreamEvent, error) {
			panic("kaboom")
		})})
	rec := postJSON(srv, "/api/chat", oneQuestion)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "internal error") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), "kaboom") {
		t.Fatalf("panic not logged: %s", logs.String())
	}
}

func TestNewRequestIDFallback(t *testing.T) {
	if id := newRequestID(); len(id) != 16 {
		t.Fatalf("id = %q", id)
	}
	prev := randRead
	randRead = func([]byte) (int, error) { return 0, errors.New("no entropy") }
	t.Cleanup(func() { randRead = prev })
	if id := newRequestID(); id != "unknown" {
		t.Fatalf("id = %q, want unknown", id)
	}
}

// plainWriter is a ResponseWriter that is neither a Flusher nor wrapped.
type plainWriter struct {
	h      http.Header
	status int
	body   bytes.Buffer
}

func newPlainWriter() *plainWriter { return &plainWriter{h: http.Header{}} }

func (p *plainWriter) Header() http.Header { return p.h }
func (p *plainWriter) WriteHeader(s int)   { p.status = s }
func (p *plainWriter) Write(b []byte) (int, error) {
	return p.body.Write(b)
}

// flushWriter adds Flush and can fail writes after N successes.
type flushWriter struct {
	*plainWriter
	okWrites int
	flushes  int
}

func (f *flushWriter) Flush() { f.flushes++ }
func (f *flushWriter) Write(b []byte) (int, error) {
	if f.okWrites == 0 {
		return 0, errors.New("write failed")
	}
	f.okWrites--
	return f.plainWriter.Write(b)
}

func TestStatusWriter(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec, status: http.StatusOK}
	if sw.Unwrap() != rec {
		t.Fatal("Unwrap() did not return the underlying writer")
	}
	sw.WriteHeader(http.StatusTeapot)
	sw.WriteHeader(http.StatusBadRequest) // ignored
	if sw.status != http.StatusTeapot || rec.Code != http.StatusTeapot {
		t.Fatalf("status = %d / %d", sw.status, rec.Code)
	}
	sw.Flush()
	if !rec.Flushed {
		t.Fatal("Flush did not reach the recorder")
	}

	// Write without WriteHeader marks the response as written with 200.
	sw2 := &statusWriter{ResponseWriter: httptest.NewRecorder(), status: http.StatusAccepted}
	if _, err := sw2.Write([]byte("x")); err != nil || sw2.status != http.StatusOK || !sw2.wrote {
		t.Fatalf("Write: err=%v status=%d wrote=%v", err, sw2.status, sw2.wrote)
	}
	if _, err := sw2.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}

	// Flush on a non-flusher is a no-op.
	(&statusWriter{ResponseWriter: newPlainWriter()}).Flush()
}

func TestSSEWriter(t *testing.T) {
	if _, err := newSSEWriter(newPlainWriter()); err == nil {
		t.Fatal("newSSEWriter() succeeded for a non-flusher")
	}

	fw := &flushWriter{plainWriter: newPlainWriter(), okWrites: 1}
	s, err := newSSEWriter(fw)
	if err != nil {
		t.Fatal(err)
	}
	if fw.status != http.StatusOK || fw.flushes != 1 {
		t.Fatalf("status=%d flushes=%d", fw.status, fw.flushes)
	}
	if err := s.event("token", map[string]string{"text": "hi"}); err != nil {
		t.Fatalf("event() error = %v", err)
	}
	if got := fw.body.String(); got != "event: token\ndata: {\"text\":\"hi\"}\n\n" {
		t.Fatalf("body = %q", got)
	}
	if err := s.event("token", make(chan int)); err == nil {
		t.Fatal("event() succeeded with unmarshalable payload")
	}
	if err := s.event("token", "x"); err == nil {
		t.Fatal("event() succeeded with failing writer")
	}
}

func TestChatHandlerRequestErrors(t *testing.T) {
	huge := `{"messages":[{"role":"user","content":"` + strings.Repeat("a", maxChatBodyBytes) + `"}]}`
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantBody   string
	}{
		{"too large", huge, http.StatusRequestEntityTooLarge, "too large"},
		{"not json", "nope", http.StatusBadRequest, "must be JSON"},
		{"unknown field", `{"messages":[],"x":1}`, http.StatusBadRequest, "must be JSON"},
		{"trailing data", oneQuestion + `{}`, http.StatusBadRequest, "single JSON object"},
		{"invalid transcript", `{"messages":[]}`, http.StatusBadRequest, "messages is required"},
	}
	srv := newServer(t, opts{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postJSON(srv, "/api/chat", tt.body)
			if rec.Code != tt.wantStatus || !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestChatHandlerCompleterError(t *testing.T) {
	srv := newServer(t, opts{completer: completerFunc(
		func(context.Context, []chat.Message, chat.CompleteOptions) (<-chan chat.StreamEvent, error) {
			return nil, errors.New("provider unavailable")
		})})
	rec := postJSON(srv, "/api/chat", oneQuestion)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "chat is unavailable") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestChatHandlerNonStreamingWriter(t *testing.T) {
	srv := newServer(t, opts{completer: eventsCompleter(chat.StreamEvent{Done: true})})
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(oneQuestion))
	w := newPlainWriter()
	srv.chatHandler(w, req)
	if w.status != http.StatusInternalServerError || !strings.Contains(w.body.String(), "streaming is not supported") {
		t.Fatalf("status=%d body=%s", w.status, w.body.String())
	}
}

func TestChatHandlerStreamEvents(t *testing.T) {
	tests := []struct {
		name   string
		events []chat.StreamEvent
		want   []string
		absent []string
	}{
		{"tokens then done", []chat.StreamEvent{{Token: "Hi"}, {Token: ""}, {Done: true}, {Token: "after"}},
			[]string{"event: token", `"text":"Hi"`, "event: done"}, []string{"after"}},
		{"channel closes without done", []chat.StreamEvent{{Token: "Hi"}},
			[]string{"event: token", "event: done"}, nil},
		{"generic error", []chat.StreamEvent{{Err: errors.New("secret detail")}},
			[]string{"event: error", "the reply was interrupted"}, []string{"secret detail", "event: done"}},
		{"timeout error", []chat.StreamEvent{{Err: context.DeadlineExceeded}},
			[]string{"event: error", "the model took too long to reply"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newServer(t, opts{completer: eventsCompleter(tt.events...)})
			rec := postJSON(srv, "/api/chat", oneQuestion)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := rec.Body.String()
			for _, w := range tt.want {
				if !strings.Contains(body, w) {
					t.Errorf("body %q missing %q", body, w)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(body, a) {
					t.Errorf("body %q should not contain %q", body, a)
				}
			}
		})
	}
}

func TestChatHandlerStopsWhenClientWriteFails(t *testing.T) {
	srv := newServer(t, opts{completer: eventsCompleter(chat.StreamEvent{Token: "a"}, chat.StreamEvent{Token: "b"})})
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(oneQuestion))
	w := &flushWriter{plainWriter: newPlainWriter(), okWrites: 0}
	srv.chatHandler(w, req) // returns instead of looping after the failed token write
	if w.status != http.StatusOK {
		t.Fatalf("status = %d", w.status)
	}
}

func TestChatPassesKnownAudienceToCompleter(t *testing.T) {
	var got chat.CompleteOptions
	srv := newServer(t, opts{completer: completerFunc(
		func(_ context.Context, _ []chat.Message, o chat.CompleteOptions) (<-chan chat.StreamEvent, error) {
			got = o
			return eventsCompleter(chat.StreamEvent{Done: true})(context.Background(), nil, o)
		})})
	postJSON(srv, "/api/chat", `{"audience":"example","messages":[{"role":"user","content":"hi"}]}`)
	if got.Audience != "example" {
		t.Fatalf("audience = %q", got.Audience)
	}
	postJSON(srv, "/api/chat", `{"audience":"nobody","messages":[{"role":"user","content":"hi"}]}`)
	if got.Audience != "" {
		t.Fatalf("unknown audience should be dropped, got %q", got.Audience)
	}
}

func TestRecordChatQuestion(t *testing.T) {
	t.Run("writes entry", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "q.jsonl")
		store, err := qlog.NewStore(path)
		if err != nil {
			t.Fatal(err)
		}
		srv := newServer(t, opts{questions: store, completer: eventsCompleter(chat.StreamEvent{Done: true})})
		postJSON(srv, "/api/chat", `{"audience":"example","messages":[{"role":"user","content":"Where are you based?"}]}`)
		waitFor(t, "question log", func() bool {
			raw, _ := os.ReadFile(path)
			return strings.Contains(string(raw), "Where are you based?") && strings.Contains(string(raw), `"audience":"example"`)
		})
	})

	t.Run("save failure is logged", func(t *testing.T) {
		store, err := qlog.NewStore(t.TempDir()) // a directory cannot be opened for append
		if err != nil {
			t.Fatal(err)
		}
		logs := &syncBuffer{}
		srv := newServer(t, opts{questions: store, logs: logs})
		srv.recordChatQuestion([]chat.Message{{Role: chat.RoleUser, Content: "q"}}, "")
		waitFor(t, "warning", func() bool { return strings.Contains(logs.String(), "chat question log") })
	})

	t.Run("skips when nothing to record", func(t *testing.T) {
		store, err := qlog.NewStore(filepath.Join(t.TempDir(), "q.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		srv := newServer(t, opts{questions: store})
		srv.recordChatQuestion(nil, "")
		srv.recordChatQuestion([]chat.Message{{Role: chat.RoleAssistant, Content: "a"}}, "")
		time.Sleep(20 * time.Millisecond)
		if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
			t.Fatalf("log file should not exist: %v", err)
		}
		// nil store is a no-op.
		newServer(t, opts{}).recordChatQuestion([]chat.Message{{Role: chat.RoleUser, Content: "q"}}, "")
	})
}

func TestAskBenHandler(t *testing.T) {
	newStore := func(t *testing.T, webhook string) (*askben.Store, string) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "ask.jsonl")
		s, err := askben.NewStore(path, webhook)
		if err != nil {
			t.Fatal(err)
		}
		return s, path
	}

	t.Run("request validation", func(t *testing.T) {
		store, _ := newStore(t, "")
		srv := newServer(t, opts{askBen: store})
		tests := []struct{ name, body, want string }{
			{"not json", "nope", "must be JSON"},
			{"unknown field", `{"question":"q","x":1}`, "must be JSON"},
			{"blank question", `{"question":"  "}`, "question is required"},
			{"too long", `{"question":"` + strings.Repeat("a", 4001) + `"}`, "too long"},
		}
		for _, tt := range tests {
			rec := postJSON(srv, "/api/ask-ben", tt.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("%s: status=%d body=%s", tt.name, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("truncates long reply", func(t *testing.T) {
		store, path := newStore(t, "")
		srv := newServer(t, opts{askBen: store})
		rec := postJSON(srv, "/api/ask-ben", `{"question":"q?","reply":"`+strings.Repeat("r", 9000)+`"}`)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
		raw, _ := os.ReadFile(path)
		if !strings.Contains(string(raw), strings.Repeat("r", 8000)+`"`) ||
			strings.Contains(string(raw), strings.Repeat("r", 8001)) {
			t.Fatalf("stored reply was not truncated to 8000 bytes: %.80q", raw)
		}
	})

	t.Run("save failure", func(t *testing.T) {
		store, err := askben.NewStore(t.TempDir(), "") // directory path cannot be opened for append
		if err != nil {
			t.Fatal(err)
		}
		srv := newServer(t, opts{askBen: store})
		rec := postJSON(srv, "/api/ask-ben", `{"question":"q?"}`)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "could not save") {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("webhook failure still accepted", func(t *testing.T) {
		hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer hook.Close()
		store, path := newStore(t, hook.URL)
		logs := &syncBuffer{}
		srv := newServer(t, opts{askBen: store, logs: logs})
		rec := postJSON(srv, "/api/ask-ben", `{"question":"q?"}`)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(logs.String(), "ask ben webhook failed") {
			t.Fatalf("webhook failure not logged: %s", logs.String())
		}
		if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "q?") {
			t.Fatalf("entry not persisted: %q", raw)
		}
	})
}

func multipartBody(t *testing.T, field, filename, data string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if field != "" {
		fw, err := mw.CreateFormFile(field, filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(fw, data)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, mw.FormDataContentType()
}

func postMultipart(srv *Server, body io.Reader, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/transcribe", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestTranscribeHandler(t *testing.T) {
	t.Run("not configured", func(t *testing.T) {
		rec := postMultipart(newServer(t, opts{}), strings.NewReader(""), "multipart/form-data; boundary=x")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d", rec.Code)
		}
	})

	t.Run("success", func(t *testing.T) {
		tr := &fakeTranscriber{text: "hello world"}
		body, ct := multipartBody(t, "audio", "clip.wav", "RIFF")
		rec := postMultipart(newServer(t, opts{transcriber: tr}), body, ct)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"text":"hello world"`) {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		if tr.filename != "clip.wav" || tr.audio != "RIFF" {
			t.Fatalf("transcriber got %q / %q", tr.filename, tr.audio)
		}
	})

	t.Run("missing audio field", func(t *testing.T) {
		body, ct := multipartBody(t, "other", "x.wav", "data")
		rec := postMultipart(newServer(t, opts{transcriber: &fakeTranscriber{}}), body, ct)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `multipart field`) {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("not multipart", func(t *testing.T) {
		rec := postMultipart(newServer(t, opts{transcriber: &fakeTranscriber{}}), strings.NewReader("plain"), "text/plain")
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d", rec.Code)
		}
	})

	t.Run("too large", func(t *testing.T) {
		body, ct := multipartBody(t, "audio", "big.webm", strings.Repeat("a", maxAudioBytes+1024))
		rec := postMultipart(newServer(t, opts{transcriber: &fakeTranscriber{}}), body, ct)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d", rec.Code)
		}
	})

	t.Run("transcriber errors map to public messages", func(t *testing.T) {
		tests := []struct {
			err  error
			want string
		}{
			{errors.New("no speech was detected"), "No speech was detected"},
			{errors.New("OPENAI_API_KEY missing"), "needs OPENAI_API_KEY"},
			{fmt.Errorf("upstream 500 with secret"), "Could not transcribe"},
		}
		for _, tt := range tests {
			body, ct := multipartBody(t, "audio", "a.webm", "x")
			rec := postMultipart(newServer(t, opts{transcriber: &fakeTranscriber{err: tt.err}}), body, ct)
			if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), tt.want) ||
				strings.Contains(rec.Body.String(), "secret") {
				t.Errorf("err=%v: status=%d body=%s", tt.err, rec.Code, rec.Body.String())
			}
		}
	})
}
