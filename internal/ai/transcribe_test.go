package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

func TestNewOpenAITranscriber(t *testing.T) {
	if _, err := NewOpenAITranscriber("  "); err == nil {
		t.Fatal("NewOpenAITranscriber() succeeded with blank key")
	}
	tr, err := NewOpenAITranscriber("key")
	if err != nil || tr == nil {
		t.Fatalf("NewOpenAITranscriber() = %v, %v", tr, err)
	}
}

func TestTranscribe(t *testing.T) {
	tests := []struct {
		name         string
		filename     string
		status       int
		body         string
		wantFilename string
		wantText     string
		wantErr      string
	}{
		{"default name", "", 200, `{"text":" hello there "}`, "audio.webm", "hello there", ""},
		{"known ext", "Clip.WAV", 200, `{"text":"hi"}`, "Clip.WAV", "hi", ""},
		{"unknown ext", "clip.exe", 200, `{"text":"hi"}`, "audio.webm", "hi", ""},
		{"empty transcript", "a.mp3", 200, `{"text":"   "}`, "a.mp3", "", "no speech"},
		{"provider error", "a.mp3", 500, `{"error":{"message":"down"}}`, "a.mp3", "", "openai transcription"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotFilename string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseMultipartForm(1 << 20); err == nil {
					if hs := r.MultipartForm.File["file"]; len(hs) > 0 {
						gotFilename = hs[0].Filename
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			tr := &OpenAITranscriber{client: openai.NewClient(
				option.WithAPIKey("k"), option.WithBaseURL(srv.URL), option.WithMaxRetries(0))}
			text, err := tr.Transcribe(context.Background(), tt.filename, strings.NewReader("RIFFdata"))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Transcribe() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Transcribe() error = %v", err)
			}
			if text != tt.wantText {
				t.Fatalf("text = %q, want %q", text, tt.wantText)
			}
			if gotFilename != tt.wantFilename {
				t.Fatalf("upload filename = %q, want %q", gotFilename, tt.wantFilename)
			}
		})
	}
}

func TestUnavailableTranscriber(t *testing.T) {
	_, err := UnavailableTranscriber{}.Transcribe(context.Background(), "a.webm", strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Fatalf("default message error = %v", err)
	}
	_, err = UnavailableTranscriber{Message: " custom "}.Transcribe(context.Background(), "a.webm", strings.NewReader(""))
	if err == nil || err.Error() != "custom" {
		t.Fatalf("custom message error = %v", err)
	}
}
