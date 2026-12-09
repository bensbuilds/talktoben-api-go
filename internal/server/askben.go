package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"talktoben.ai/services/api/internal/askben"
	"talktoben.ai/services/api/internal/ratelimit"
)

// nonNullString decodes a JSON string and rejects explicit JSON null.
// Standard encoding/json silently treats null as "" for string fields.
type nonNullString string

// UnmarshalJSON rejects JSON null and non-strings instead of treating them as empty.
func (s *nonNullString) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return errors.New("must be a string, not null")
	}
	var v string
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*s = nonNullString(v)
	return nil
}

type askBenRequest struct {
	Question nonNullString `json:"question"`
	Reply    nonNullString `json:"reply"`
}

func (s *Server) askBenHandler(w http.ResponseWriter, r *http.Request) {
	if s.askBen == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: "ask ben is not configured"})
		return
	}

	var body askBenRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "request body must be JSON with a question"})
		return
	}
	rawQuestion := string(body.Question)
	if utf8.RuneCountInString(rawQuestion) > 4000 {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "question is too long"})
		return
	}
	question := strings.TrimSpace(rawQuestion)
	if question == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "question is required"})
		return
	}
	reply := strings.TrimSpace(string(body.Reply))
	if len(reply) > 8000 {
		reply = reply[:8000]
	}
	if !s.allow(w, r, ratelimit.RouteAskBen, true) {
		return
	}

	entry := askben.Entry{
		ID:        newRequestID(),
		CreatedAt: time.Now().UTC(),
		Question:  question,
		Reply:     reply,
	}
	if err := s.askBen.Save(r.Context(), entry); err != nil {
		var notify *askben.NotifyError
		if errors.As(err, &notify) {
			s.log.Warn("ask ben webhook failed", "err", notify.Err, "id", entry.ID)
		} else {
			s.log.Error("ask ben save", "err", err)
			writeJSON(w, http.StatusInternalServerError, errorBody{Error: "could not save question"})
			return
		}
	}

	s.log.Info("ask ben recorded",
		"id", entry.ID,
		"question", entry.Question,
	)
	writeJSON(w, http.StatusAccepted, struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	}{
		ID:      entry.ID,
		Message: "Thanks — this was sent to Ben to review.",
	})
}
