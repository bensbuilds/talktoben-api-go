// Package server is the HTTP edge of the API.
// Handlers stay thin. Profile and chat rules live in their own packages.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"talktoben.ai/services/api/internal/askben"
	"talktoben.ai/services/api/internal/chat"
	"talktoben.ai/services/api/internal/content"
	"talktoben.ai/services/api/internal/profile"
	"talktoben.ai/services/api/internal/qlog"
	"talktoben.ai/services/api/internal/ratelimit"
	"talktoben.ai/services/api/internal/roleoverlay"
)

const requestTimeout = 5 * time.Second

// Server serves the public API.
type Server struct {
	log          *slog.Logger
	content      *content.Store
	completer    chat.Completer
	askBen       *askben.Store
	questions    *qlog.Store
	limiter      ratelimit.Limiter
	corsOrigins  map[string]struct{}
	overlays     *roleoverlay.Store
	fetchPosting func(context.Context, string) (string, error)
}

// New builds a server. log may be nil, in which case slog.Default is used.
// store supplies the profile and audience overlays. It is read on every
// request, so a reload takes effect without a restart.
// completer may be nil, in which case the stub is used.
// askBen may be nil, in which case POST /api/ask-ben returns 503.
// questions may be nil, in which case chat questions are not logged.
func New(
	log *slog.Logger,
	store *content.Store,
	corsOrigin string,
	completer chat.Completer,
	askBen *askben.Store,
	questions *qlog.Store,
) *Server {
	if log == nil {
		log = slog.Default()
	}
	if completer == nil {
		completer = chat.StubCompleter{}
	}
	return &Server{
		log:          log,
		content:      store,
		completer:    completer,
		askBen:       askBen,
		questions:    questions,
		limiter:      ratelimit.NewMemory(),
		corsOrigins:  originSet(corsOrigin),
		overlays:     roleoverlay.NewStore(),
		fetchPosting: roleoverlay.Fetch,
	}
}

// SetOverlayStore shares generated overlays with the chat completer.
// A nil store is ignored.
func (s *Server) SetOverlayStore(store *roleoverlay.Store) {
	if store != nil {
		s.overlays = store
	}
}

// SetLimiter replaces the in-memory counter. A nil limiter is ignored.
func (s *Server) SetLimiter(l ratelimit.Limiter) {
	if l != nil {
		s.limiter = l
	}
}

// allow writes 429 when the caller is over the route budget.
// A counter outage stops Ask Ben and lets chat continue, because chat can still spend the OpenAI cap.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, route string, failClosed bool) bool {
	ip := ratelimit.ClientIP(r)
	allowed, err := s.limiter.Allow(r.Context(), ip, route)
	if err != nil {
		s.log.Warn("rate limit", "route", route, "err", err)
		if failClosed {
			writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: "rate limit is unavailable"})
			return false
		}
		return true
	}
	if !allowed {
		s.log.Warn("rate limit exceeded", "route", route, "ip", ip)
		writeJSON(w, http.StatusTooManyRequests, errorBody{Error: "too many requests"})
		return false
	}
	return true
}

func originSet(raw string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(part)
		if origin == "" {
			continue
		}
		set[origin] = struct{}{}
	}
	return set
}

// Handler is the fully wrapped HTTP handler.
//
// Short JSON routes sit behind TimeoutHandler. POST /api/chat is mounted outside that timeout so slower
// model calls can finish.
func (s *Server) Handler() http.Handler {
	short := http.NewServeMux()
	short.HandleFunc("/health", allowMethod(http.MethodGet, s.health))
	short.HandleFunc("/api/profile", allowMethod(http.MethodGet, s.profileHandler))
	short.HandleFunc("/api/ask-ben", allowMethod(http.MethodPost, s.askBenHandler))
	short.HandleFunc("/", s.notFound)

	root := http.NewServeMux()
	root.Handle("/api/chat", allowMethod(http.MethodPost, s.chatHandler))
	root.Handle("/api/role-overlays", allowMethod(http.MethodPost, s.roleOverlayHandler))
	root.Handle("/", http.TimeoutHandler(short, requestTimeout, "{\"error\":\"timeout\"}\n"))

	var handler http.Handler = root
	handler = s.cors(handler)
	handler = s.logRequests(handler)
	handler = s.recover(handler)
	return handler
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "ok"})
}

func (s *Server) profileHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.profileFor(r.URL.Query().Get("for")))
}

func (s *Server) profileFor(audienceID string) profile.Profile {
	current := s.content.Current()
	doc := current.Profile
	doc.Audience = nil
	a, ok := s.lookupAudience(audienceID)
	if !ok {
		return doc
	}
	merged := a.ApplyToProfile(doc)
	meta := a.Meta()
	merged.Audience = &profile.AudienceMeta{
		ID:      meta.ID,
		Label:   meta.Label,
		Company: meta.Company,
	}
	return merged
}

func (s *Server) notFound(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, errorBody{Error: "not found"})
}

func allowMethod(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method && (method != http.MethodGet || r.Method != http.MethodHead) {
			w.Header().Set("Allow", method)
			writeJSON(w, http.StatusMethodNotAllowed, errorBody{Error: "method not allowed"})
			return
		}
		next(w, r)
	}
}

type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Origin")
		if origin := r.Header.Get("Origin"); s.allowsOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) allowsOrigin(origin string) bool {
	_, ok := s.corsOrigins[origin]
	return ok
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = newRequestID()
		}
		w.Header().Set("X-Request-ID", id)
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		s.log.Info("request",
			"request_id", id,
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "path", r.URL.Path, "err", rec)
				writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// randRead fills b with random bytes. Tests replace it to exercise failure.
var randRead = rand.Read

func newRequestID() string {
	var buf [8]byte
	if _, err := randRead(buf[:]); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(buf[:])
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

// WriteHeader records the status code once and forwards it.
func (w *statusWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.status = status
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}

// Write records status 200 when the handler never called WriteHeader.
func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.status = http.StatusOK
		w.wrote = true
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap returns the underlying ResponseWriter.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Flush flushes the underlying writer when it supports flushing.
func (w *statusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
