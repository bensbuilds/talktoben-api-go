package server

import (
	"net/http"
	"strings"
)

const maxAudioBytes = 4 << 20 // 4 MiB — enough for short dictation clips

func (s *Server) transcribeHandler(w http.ResponseWriter, r *http.Request) {
	if s.transcriber == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorBody{
			Error: "Speech-to-text is not configured on the API.",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAudioBytes+512)
	if err := r.ParseMultipartForm(maxAudioBytes); err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{
			Error: "That recording is too large. Try a shorter clip.",
		})
		return
	}

	file, header, err := r.FormFile("audio")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{
			Error: "Expected multipart field \"audio\".",
		})
		return
	}
	defer func() { _ = file.Close() }()

	filename := "audio.webm"
	if header != nil && strings.TrimSpace(header.Filename) != "" {
		filename = header.Filename
	}

	text, err := s.transcriber.Transcribe(r.Context(), filename, file)
	if err != nil {
		s.log.Warn("transcribe failed", "err", err)
		writeJSON(w, http.StatusBadGateway, errorBody{Error: publicTranscribeError(err)})
		return
	}

	writeJSON(w, http.StatusOK, struct {
		Text string `json:"text"`
	}{Text: text})
}

func publicTranscribeError(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "no speech"):
		return "No speech was detected. Click the mic, speak, then click again."
	case strings.Contains(msg, "OPENAI_API_KEY"):
		return "Speech-to-text needs OPENAI_API_KEY on the API."
	default:
		return "Could not transcribe that recording. Try again."
	}
}
