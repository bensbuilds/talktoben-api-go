package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/ratelimit"
	"talktoben.ai/services/api/internal/roleoverlay"
)

const maxRoleOverlayBodyBytes = 8 << 10

type roleOverlayRequest struct {
	URL string `json:"url"`
}

type roleOverlayDone struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Company string `json:"company"`
}

func (s *Server) lookupAudience(id string) (audience.Audience, bool) {
	if a, ok := s.content.Current().Audiences.Lookup(id); ok {
		return a, true
	}
	if s.overlays == nil {
		return audience.Audience{}, false
	}
	return s.overlays.Lookup(id)
}

func (s *Server) roleOverlayHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRoleOverlayBodyBytes)
	var body roleOverlayRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: "request body is too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "request body must be JSON with a url"})
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "request body must contain a single JSON object"})
		return
	}
	canonical, err := roleoverlay.CanonicalURL(body.URL)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: err.Error()})
		return
	}
	if !s.allow(w, r, ratelimit.RouteRoleOverlay, true) {
		return
	}
	stream, err := newSSEWriter(w)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "streaming is not supported"})
		return
	}
	id := roleoverlay.RoleID(canonical)
	if existing, ok := s.overlays.Lookup(id); ok {
		_ = stream.event("progress", roleoverlay.Step{Step: "saved", Label: "Using the saved overlay"})
		_ = stream.event("done", donePayload(existing))
		return
	}
	doc, err := roleoverlay.Build(r.Context(), canonical, s.fetchPosting, func(step roleoverlay.Step) {
		_ = stream.event("progress", step)
	})
	if err != nil {
		s.log.Warn("role overlay", "host", postingHost(canonical), "err", err)
		_ = stream.event("error", errorBody{Error: err.Error()})
		return
	}
	s.overlays.Put(doc)
	_ = stream.event("done", donePayload(doc))
}

func donePayload(doc audience.Audience) roleOverlayDone {
	return roleOverlayDone{ID: doc.ID, Label: doc.Label, Company: doc.Company}
}

func postingHost(raw string) string {
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	}
	if i := strings.IndexAny(raw, "/?#"); i >= 0 {
		return raw[:i]
	}
	return raw
}
