package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

const transcribeTimeout = 45 * time.Second

// Transcriber turns short browser recordings into text.
type Transcriber interface {
	Transcribe(ctx context.Context, filename string, audio io.Reader) (string, error)
}

// OpenAITranscriber calls OpenAI audio transcriptions (Whisper).
type OpenAITranscriber struct {
	client openai.Client
}

// NewOpenAITranscriber builds a Whisper-backed transcriber.
func NewOpenAITranscriber(apiKey string) (*OpenAITranscriber, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, errors.New("OPENAI_API_KEY is required for transcription")
	}
	return &OpenAITranscriber{client: openai.NewClient(option.WithAPIKey(key))}, nil
}

type namedAudio struct {
	io.Reader
	name string
}

func (n namedAudio) Filename() string { return n.name }

// Transcribe sends audio to whisper-1 and returns the transcript text.
func (t *OpenAITranscriber) Transcribe(ctx context.Context, filename string, audio io.Reader) (string, error) {
	name := strings.TrimSpace(filename)
	if name == "" {
		name = "audio.webm"
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".webm", ".wav", ".mp3", ".mp4", ".m4a", ".ogg", ".flac":
	default:
		name = "audio.webm"
	}

	ctx, cancel := context.WithTimeout(ctx, transcribeTimeout)
	defer cancel()

	res, err := t.client.Audio.Transcriptions.New(ctx, openai.AudioTranscriptionNewParams{
		File: namedAudio{Reader: audio, name: name},
		// Whisper-1 remains the current default; OpenAI announced a 2027-02-26 sunset.
		Model:    openai.AudioModelWhisper1, //nolint:staticcheck // SA1019: replacement TBD before shutdown date
		Language: openai.String("en"),
	})
	if err != nil {
		return "", fmt.Errorf("openai transcription: %w", err)
	}
	text := strings.TrimSpace(res.AsTranscription().Text)
	if text == "" {
		return "", errors.New("no speech was detected in the recording")
	}
	return text, nil
}

// UnavailableTranscriber explains that dictation needs an API key.
type UnavailableTranscriber struct {
	Message string
}

// Transcribe always fails with the configured (or default) explanation.
func (u UnavailableTranscriber) Transcribe(context.Context, string, io.Reader) (string, error) {
	msg := strings.TrimSpace(u.Message)
	if msg == "" {
		msg = "Speech-to-text needs OPENAI_API_KEY on the API."
	}
	return "", errors.New(msg)
}
