// Package config reads process environment into the API settings.
// Missing optional values fall back to local-development defaults.
// Invalid values fail startup instead of being coerced.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Provider names for CHAT_PROVIDER.
const (
	ProviderOpenAI = "openai"
	ProviderStub   = "stub"
)

// Config is the subset of environment the process needs.
// It is built once in main and passed into the server, the same way a
// .NET host binds IOptions<T> at startup and injects it.
type Config struct {
	Addr                string
	CORSAllowedOrigin   string
	LogLevel            slog.Level
	LogJSON             bool
	ChatProvider        string
	OpenAIAPIKey        string
	OpenAIModel         string
	MaxOutputTokens     int64
	AskBenLogPath       string
	AskBenWebhookURL    string
	ChatQuestionLogPath string
	ContentS3Bucket     string
	ContentDir          string
	ContentPoll         time.Duration
	AWSRegion           string
	RateLimitTable      string
}

// FromEnv reads configuration. ADDR wins over PORT when both are set.
// PORT is the variable App Runner and most container hosts provide.
//
// CORS_ALLOWED_ORIGIN is one exact origin, or a comma-separated list.
// A wildcard is rejected.
//
// Chat provider selection:
//   - CHAT_PROVIDER=openai|stub
//   - If unset: openai when OPENAI_API_KEY is present, otherwise stub
func FromEnv() (Config, error) {
	origin, err := normalizeCORSOrigins(os.Getenv("CORS_ALLOWED_ORIGIN"))
	if err != nil {
		return Config{}, err
	}

	key := strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("CHAT_PROVIDER")))
	if provider == "" {
		if key != "" {
			provider = ProviderOpenAI
		} else {
			provider = ProviderStub
		}
	}
	if provider != ProviderOpenAI && provider != ProviderStub {
		return Config{}, fmt.Errorf("CHAT_PROVIDER must be %q or %q", ProviderOpenAI, ProviderStub)
	}
	if provider == ProviderOpenAI && key == "" {
		return Config{}, fmt.Errorf("OPENAI_API_KEY is required when CHAT_PROVIDER=%s", ProviderOpenAI)
	}

	model := strings.TrimSpace(os.Getenv("OPENAI_MODEL"))
	if model == "" {
		model = "gpt-4.1-mini"
	}

	maxTokens, err := intFromEnv("OPENAI_MAX_OUTPUT_TOKENS", 700)
	if err != nil {
		return Config{}, err
	}
	if maxTokens < 64 || maxTokens > 4096 {
		return Config{}, fmt.Errorf("OPENAI_MAX_OUTPUT_TOKENS must be between 64 and 4096")
	}

	askBenLog := strings.TrimSpace(os.Getenv("ASK_BEN_LOG_PATH"))
	if askBenLog == "" {
		askBenLog = "data/ask-ben.jsonl"
	}
	chatQLog := strings.TrimSpace(os.Getenv("CHAT_QUESTION_LOG_PATH"))
	if chatQLog == "" {
		chatQLog = "data/chat-questions.jsonl"
	}

	pollSeconds, err := intFromEnv("CONTENT_POLL_SECONDS", 60)
	if err != nil {
		return Config{}, err
	}
	if pollSeconds < 10 || pollSeconds > 3600 {
		return Config{}, fmt.Errorf("CONTENT_POLL_SECONDS must be between 10 and 3600")
	}

	region := strings.TrimSpace(os.Getenv("AWS_REGION"))
	if region == "" {
		region = strings.TrimSpace(os.Getenv("AWS_DEFAULT_REGION"))
	}
	if region == "" {
		region = "us-east-2"
	}

	cfg := Config{
		Addr:                listenAddr(),
		CORSAllowedOrigin:   origin,
		LogLevel:            slog.LevelInfo,
		LogJSON:             strings.EqualFold(os.Getenv("LOG_FORMAT"), "json"),
		ChatProvider:        provider,
		OpenAIAPIKey:        key,
		OpenAIModel:         model,
		MaxOutputTokens:     maxTokens,
		AskBenLogPath:       askBenLog,
		AskBenWebhookURL:    strings.TrimSpace(os.Getenv("ASK_BEN_WEBHOOK_URL")),
		ChatQuestionLogPath: chatQLog,
		ContentS3Bucket:     strings.TrimSpace(os.Getenv("CONTENT_S3_BUCKET")),
		ContentDir:          strings.TrimSpace(os.Getenv("CONTENT_DIR")),
		ContentPoll:         time.Duration(pollSeconds) * time.Second,
		AWSRegion:           region,
		RateLimitTable:      strings.TrimSpace(os.Getenv("RATE_LIMIT_TABLE")),
	}
	level := strings.TrimSpace(os.Getenv("LOG_LEVEL"))
	if level == "" {
		return cfg, nil
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(level)); err != nil {
		return Config{}, fmt.Errorf("LOG_LEVEL %q: %w", level, err)
	}
	return cfg, nil
}

// normalizeCORSOrigins returns a comma-separated list of exact origins.
// A blank value is the local Next.js origin. Empty entries and "*" fail startup.
func normalizeCORSOrigins(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "http://localhost:3000"
	}
	seen := map[string]struct{}{}
	var origins []string
	for _, part := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(part)
		if origin == "" || strings.Contains(origin, "*") {
			return "", fmt.Errorf("CORS_ALLOWED_ORIGIN must be explicit origins")
		}
		if _, ok := seen[origin]; ok {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	return strings.Join(origins, ","), nil
}

func listenAddr() string {
	if addr := strings.TrimSpace(os.Getenv("ADDR")); addr != "" {
		return addr
	}
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		return ":" + port
	}
	return ":8080"
}

func intFromEnv(key string, fallback int64) (int64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s %q: %w", key, raw, err)
	}
	return n, nil
}
