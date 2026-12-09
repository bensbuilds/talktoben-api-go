package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"talktoben.ai/services/api/internal/ai"
	"talktoben.ai/services/api/internal/chat"
	"talktoben.ai/services/api/internal/qlog"
	"talktoben.ai/services/api/internal/ratelimit"
)

const maxChatBodyBytes = 256 << 10 // 256 KiB

type chatRequestBody struct {
	Messages []chat.Message `json:"messages"`
	Audience nonNullString  `json:"audience"`
}

func (s *Server) chatHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxChatBodyBytes)

	var body chatRequestBody
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: "request body is too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "request body must be JSON with a messages array"})
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "request body must contain a single JSON object"})
		return
	}
	req := chat.Request{
		Messages: body.Messages,
		Audience: string(body.Audience),
	}
	if err := chat.Validate(req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: err.Error()})
		return
	}
	if !s.allow(w, r, ratelimit.RouteChat, false) {
		return
	}

	audienceID := ""
	if a, ok := s.content.Current().Audiences.Lookup(req.Audience); ok {
		audienceID = a.ID
	}

	s.recordChatQuestion(req.Messages, audienceID)

	events, err := s.completer.Complete(r.Context(), req.Messages, chat.CompleteOptions{Audience: audienceID})
	if err != nil {
		s.log.Error("chat complete", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "chat is unavailable"})
		return
	}

	stream, err := newSSEWriter(w)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "streaming is not supported"})
		return
	}

	for event := range events {
		if event.Err != nil {
			s.log.Error("chat stream", "err", event.Err)
			msg := ai.PublicMessage(event.Err)
			if msg == "" {
				msg = "the reply was interrupted"
			}
			_ = stream.event("error", chat.ErrorEvent{Error: msg})
			return
		}
		if event.Done {
			_ = stream.event("done", map[string]any{})
			return
		}
		if event.Token == "" {
			continue
		}
		if err := stream.event("token", chat.TokenEvent{Text: event.Token}); err != nil {
			return
		}
	}
	_ = stream.event("done", map[string]any{})
}

// recordChatQuestion stores the latest user turn for FAQ review.
// Full transcripts stay browser-side; this only keeps the new question.
func (s *Server) recordChatQuestion(messages []chat.Message, audienceID string) {
	if s.questions == nil || len(messages) == 0 {
		return
	}
	last := messages[len(messages)-1]
	if last.Role != chat.RoleUser {
		return
	}
	entry := qlog.Entry{
		ID:        newRequestID(),
		CreatedAt: time.Now().UTC(),
		Question:  last.Content,
		Audience:  audienceID,
	}
	go func() {
		if err := s.questions.Save(entry); err != nil {
			s.log.Warn("chat question log", "err", err)
		}
	}()
}
