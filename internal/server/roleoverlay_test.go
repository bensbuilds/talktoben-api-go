package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/roleoverlay"
)

func TestRoleOverlayCreateAndReuse(t *testing.T) {
	srv := testServer(t)
	calls := 0
	page := "<title>Senior Backend Engineer @ Example.com</title><p>" + strings.Repeat("systems ", 30) + "</p>"
	srv.fetchPosting = func(context.Context, string) (string, error) {
		calls++
		return page, nil
	}
	body := `{"url":"https://www.owner.com/careers/role?=0b373b8f-ca11-4a4a-ad68-76ffd79a35d6"}`
	rec := postJSON(srv, "/api/role-overlays", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "event: done") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"id":"role-0e3663d616e3abbc"`) {
		t.Fatalf("body %s", rec.Body.String())
	}
	again := postJSON(srv, "/api/role-overlays", body)
	if calls != 1 || !strings.Contains(again.Body.String(), "Using the saved overlay") {
		t.Fatalf("calls %d body %s", calls, again.Body.String())
	}

	res := get(t, srv, "/api/profile?for=role-0e3663d616e3abbc", "http://localhost:3000")
	var profile struct {
		Audience *struct {
			ID, Company string
		} `json:"audience"`
		OpeningMessage string `json:"openingMessage"`
	}
	decode(t, res, &profile)
	if profile.Audience == nil || profile.Audience.ID != "role-0e3663d616e3abbc" || profile.Audience.Company != "Example.com" {
		t.Fatalf("profile audience %+v", profile.Audience)
	}
	if !strings.Contains(profile.OpeningMessage, "Example.com") {
		t.Fatalf("opening %q", profile.OpeningMessage)
	}

	chat := postJSON(srv, "/api/chat", `{"messages":[{"role":"user","content":"How does this map?"}],"audience":"role-0e3663d616e3abbc"}`)
	if !strings.Contains(chat.Body.String(), "role-0e3663d616e3abbc") {
		t.Fatalf("chat %s", chat.Body.String())
	}

	srv.overlays.Put(audience.Audience{
		ID: "example", Label: "Generated", Company: "Generated Co", OpeningMessage: "Hi", Guidance: "No.",
	})
	curated := get(t, srv, "/api/profile?for=example", "http://localhost:3000")
	var curatedBody struct {
		Audience *struct{ Company string } `json:"audience"`
	}
	decode(t, curated, &curatedBody)
	if curatedBody.Audience == nil || curatedBody.Audience.Company != "Example Corp" {
		t.Fatalf("curated %+v", curatedBody.Audience)
	}
}

func TestRoleOverlayRejectsBadRequests(t *testing.T) {
	srv := testServer(t)
	cases := []struct {
		body   string
		status int
	}{
		{`{"url":`, http.StatusBadRequest},
		{`{"url":"https://example.com","extra":1}`, http.StatusBadRequest},
		{`{"url":"https://example.com"}{"url":"https://example.com/2"}`, http.StatusBadRequest},
		{`{"url":"http://example.com/jobs"}`, http.StatusBadRequest},
		{`{"url":"https://127.0.0.1/jobs"}`, http.StatusBadRequest},
		{`{"url":"` + strings.Repeat("x", 9000) + `"}`, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		rec := postJSON(srv, "/api/role-overlays", tc.body)
		if rec.Code != tc.status {
			t.Fatalf("body %q status %d want %d (%s)", tc.body[:20], rec.Code, tc.status, rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/role-overlays", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestRoleOverlayFailures(t *testing.T) {
	srv := testServer(t)
	srv.fetchPosting = func(context.Context, string) (string, error) {
		return "", errors.New("down")
	}
	rec := postJSON(srv, "/api/role-overlays", `{"url":"https://example.com/jobs/1"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "the posting could not be fetched") {
		t.Fatalf("fetch %d %s", rec.Code, rec.Body.String())
	}
	srv.fetchPosting = func(context.Context, string) (string, error) {
		return "<p>short</p>", nil
	}
	short := postJSON(srv, "/api/role-overlays", `{"url":"https://example.com/jobs/2"}`)
	if !strings.Contains(short.Body.String(), "did not include a job posting") {
		t.Fatalf("short %s", short.Body.String())
	}
	srv.fetchPosting = nil
	missing := postJSON(srv, "/api/role-overlays", `{"url":"https://example.com/jobs/3"}`)
	if !strings.Contains(missing.Body.String(), "the posting could not be fetched") {
		t.Fatalf("nil fetch %s", missing.Body.String())
	}

	bare := &bareWriter{hdr: http.Header{}}
	req := httptest.NewRequest(http.MethodPost, "/api/role-overlays", strings.NewReader(`{"url":"https://example.com/jobs/4"}`))
	srv.roleOverlayHandler(bare, req)
	if bare.code != http.StatusInternalServerError {
		t.Fatalf("flush status %d body %s", bare.code, bare.body.String())
	}

	before := srv.overlays
	srv.SetOverlayStore(nil)
	if srv.overlays != before {
		t.Fatal("nil store replaced the existing one")
	}
	fresh := roleoverlay.NewStore()
	srv.SetOverlayStore(fresh)
	if srv.overlays != fresh {
		t.Fatal("store was not replaced")
	}
	srv.overlays = nil
	if _, ok := srv.lookupAudience("example"); !ok {
		t.Fatal("curated lookup")
	}
	if _, ok := srv.lookupAudience("missing"); ok {
		t.Fatal("unknown lookup")
	}
	if postingHost("https://jobs.ashbyhq.com/owner/abc") != "jobs.ashbyhq.com" {
		t.Fatal(postingHost("https://jobs.ashbyhq.com/owner/abc"))
	}
	if postingHost("example.com") != "example.com" {
		t.Fatal(postingHost("example.com"))
	}
}

func TestRoleOverlayRateLimit(t *testing.T) {
	srv := testServer(t)
	srv.fetchPosting = func(context.Context, string) (string, error) {
		return "<title>Role @ Co</title><p>" + strings.Repeat("work ", 20) + "</p>", nil
	}
	var last int
	for i := 0; i < 5; i++ {
		rec := postJSON(srv, "/api/role-overlays", `{"url":"https://example.com/jobs/`+string(rune('a'+i))+`"}`)
		last = rec.Code
		if rec.Code != http.StatusOK {
			t.Fatalf("call %d status %d %s", i, rec.Code, rec.Body.String())
		}
	}
	blocked := postJSON(srv, "/api/role-overlays", `{"url":"https://example.com/jobs/z"}`)
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("blocked %d after %d", blocked.Code, last)
	}
	srv.SetLimiter(stubLimiter{err: errors.New("dynamo down")})
	down := postJSON(srv, "/api/role-overlays", `{"url":"https://example.com/jobs/y"}`)
	if down.Code != http.StatusServiceUnavailable {
		t.Fatalf("limiter %d", down.Code)
	}
}

type bareWriter struct {
	hdr  http.Header
	code int
	body strings.Builder
}

func (b *bareWriter) Header() http.Header { return b.hdr }
func (b *bareWriter) Write(p []byte) (int, error) {
	return b.body.Write(p)
}
func (b *bareWriter) WriteHeader(code int) { b.code = code }
