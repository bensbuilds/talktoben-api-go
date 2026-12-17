package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talktoben.ai/services/api/internal/askben"
	"talktoben.ai/services/api/internal/chat"
	"talktoben.ai/services/api/internal/content"
	"talktoben.ai/services/api/internal/profile"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	store := content.LoadForTest(t)
	return New(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		content.NewStore(store),
		"http://localhost:3000",
		chat.StubCompleter{Delay: time.Millisecond},
		nil,
		nil,
	)
}

func TestHealth(t *testing.T) {
	res := get(t, testServer(t), "/health", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	var body struct {
		Status string `json:"status"`
	}
	decode(t, res, &body)
	if body.Status != "ok" {
		t.Fatalf("status field = %q, want ok", body.Status)
	}
}

func TestProfile(t *testing.T) {
	res := get(t, testServer(t), "/api/profile", "http://localhost:3000")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("ACAO = %q", got)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}
	if res.Header.Get("Strict-Transport-Security") != "max-age=31536000; includeSubDomains" {
		t.Fatal("missing HSTS header")
	}
	if res.Header.Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Fatal("missing referrer policy")
	}
	if res.Header.Get("Permissions-Policy") != "camera=(), microphone=(), geolocation=()" {
		t.Fatal("missing permissions policy")
	}
	var body profile.Profile
	decode(t, res, &body)
	if body.Name != "Benjamin" || body.DisplayName == "" {
		t.Fatalf("unexpected profile: %+v", body)
	}
	if len(body.Starters) == 0 {
		t.Fatal("profile has no starters")
	}
	if body.Audience != nil {
		t.Fatalf("default profile should omit audience, got %+v", body.Audience)
	}
}

func TestProfileWithAudience(t *testing.T) {
	res := get(t, testServer(t), "/api/profile?for=example", "http://localhost:3000")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	var body profile.Profile
	decode(t, res, &body)
	if body.Audience == nil || body.Audience.ID != "example" {
		t.Fatalf("audience = %+v, want example", body.Audience)
	}
	if body.Audience.Company != "Example Corp" {
		t.Fatalf("company = %q", body.Audience.Company)
	}
	if !strings.Contains(body.OpeningMessage, "Example Corp") {
		t.Fatalf("openingMessage = %q, want Example Corp tailored greeting", body.OpeningMessage)
	}
	unknown := get(t, testServer(t), "/api/profile?for=not-a-real-audience", "")
	var plain profile.Profile
	decode(t, unknown, &plain)
	if plain.Audience != nil {
		t.Fatalf("unknown audience should fall back, got %+v", plain.Audience)
	}
}

func TestChatWithAudienceMentionsOverlayInStub(t *testing.T) {
	srv := testServer(t)
	body := `{"messages":[{"role":"user","content":"What have you built recently?"}],"audience":"example"}`
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body))
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}
	raw := res.Body.String()
	if !strings.Contains(raw, "example") {
		t.Fatalf("stub reply should mention audience id, got %q", raw)
	}
}

func TestCORSAllowsEachListedOrigin(t *testing.T) {
	store := content.LoadForTest(t)
	srv := New(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		content.NewStore(store),
		" http://localhost:3000, ,https://angular.talktoben.ai ",
		chat.StubCompleter{},
		nil,
		nil,
	)
	for _, origin := range []string{"http://localhost:3000", "https://angular.talktoben.ai"} {
		res := get(t, srv, "/health", origin)
		if got := res.Header.Get("Access-Control-Allow-Origin"); got != origin {
			t.Fatalf("origin %s ACAO = %q", origin, got)
		}
	}
	res := get(t, srv, "/health", "https://evil.example")
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("ACAO = %q, want empty", got)
	}
}

func TestProfileHidesUnapprovedOrigin(t *testing.T) {
	res := get(t, testServer(t), "/api/profile", "https://evil.example")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("ACAO = %q, want empty", got)
	}
}

func TestPreflightIncludesPost(t *testing.T) {
	srv := testServer(t)
	req := httptest.NewRequest(http.MethodOptions, "/api/chat", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", res.Code)
	}
	allow := res.Header().Get("Access-Control-Allow-Methods")
	if !strings.Contains(allow, "POST") {
		t.Fatalf("Allow-Methods = %q, want POST", allow)
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	srv := testServer(t)

	missing := get(t, srv, "/missing", "")
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", missing.StatusCode)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/profile", strings.NewReader("{}"))
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", res.Code)
	}
	if allow := res.Header().Get("Allow"); allow != http.MethodGet {
		t.Fatalf("Allow = %q, want GET", allow)
	}
}

func TestRequestIDEcho(t *testing.T) {
	srv := testServer(t)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("X-Request-ID", "trace-123")
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)
	if got := res.Header().Get("X-Request-ID"); got != "trace-123" {
		t.Fatalf("request id = %q", got)
	}
}

func TestChatStreamsTokens(t *testing.T) {
	srv := testServer(t)
	body := `{"messages":[{"role":"user","content":"What have you built recently?"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body))
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}
	if ct := res.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("ACAO = %q", got)
	}

	raw := res.Body.String()
	if !strings.Contains(raw, "event: token") {
		t.Fatalf("missing token events in %q", raw)
	}
	if !strings.Contains(raw, "event: done") {
		t.Fatalf("missing done event in %q", raw)
	}
	joined := joinSSETokenText(t, raw)
	if !strings.Contains(joined, "stub chat provider") {
		t.Fatalf("joined reply = %q, want stub notice", joined)
	}
}

func joinSSETokenText(t *testing.T, raw string) string {
	t.Helper()
	var built strings.Builder
	for block := range strings.SplitSeq(raw, "\n\n") {
		if !strings.Contains(block, "event: token") {
			continue
		}
		for line := range strings.SplitSeq(block, "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var payload chat.TokenEvent
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload); err != nil {
				t.Fatalf("token payload: %v", err)
			}
			built.WriteString(payload.Text)
		}
	}
	return built.String()
}

func TestChatRejectsInvalidBody(t *testing.T) {
	srv := testServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"messages":[]}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.Code)
	}
}

func TestAskBenUnavailableWithoutStore(t *testing.T) {
	srv := testServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/ask-ben", strings.NewReader(
		`{"question":"Favorite movie?","reply":"I will have to ask the real Ben."}`,
	))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", res.Code)
	}
}

func TestAskBenRecordsJSONL(t *testing.T) {
	contentStore := content.NewStore(content.LoadForTest(t))
	path := filepath.Join(t.TempDir(), "ask-ben.jsonl")
	store, err := askben.NewStore(path, "")
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	srv := New(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		contentStore,
		"http://localhost:3000",
		chat.StubCompleter{Delay: time.Millisecond},
		store,
		nil,
	)

	req := httptest.NewRequest(http.MethodPost, "/api/ask-ben", strings.NewReader(
		`{"question":"Favorite movie?","reply":"I will have to ask the real Ben about that."}`,
	))
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	srv.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !strings.Contains(string(raw), "Favorite movie?") {
		t.Fatalf("log missing question: %s", raw)
	}
}

func get(t *testing.T, srv *Server, path, origin string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec.Result()
}

func decode(t *testing.T, res *http.Response, dest any) {
	t.Helper()
	defer func() { _ = res.Body.Close() }()
	if err := json.NewDecoder(res.Body).Decode(dest); err != nil {
		t.Fatalf("decode: %v", err)
	}
}
