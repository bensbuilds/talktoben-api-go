package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestFromEnvDefaultsToStubWithoutKey(t *testing.T) {
	t.Setenv("ADDR", "")
	t.Setenv("PORT", "")
	t.Setenv("CORS_ALLOWED_ORIGIN", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("LOG_FORMAT", "")
	t.Setenv("CHAT_PROVIDER", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_MODEL", "")
	t.Setenv("OPENAI_MAX_OUTPUT_TOKENS", "")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Fatalf("Addr = %q, want :8080", cfg.Addr)
	}
	if cfg.ChatProvider != ProviderStub {
		t.Fatalf("ChatProvider = %q, want stub", cfg.ChatProvider)
	}
	if cfg.OpenAIModel != "gpt-4.1-mini" {
		t.Fatalf("OpenAIModel = %q", cfg.OpenAIModel)
	}
	if cfg.MaxOutputTokens != 700 {
		t.Fatalf("MaxOutputTokens = %d", cfg.MaxOutputTokens)
	}
}

func TestFromEnvSelectsOpenAIWhenKeyPresent(t *testing.T) {
	t.Setenv("CHAT_PROVIDER", "")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_MODEL", "gpt-4.1-mini")
	t.Setenv("OPENAI_MAX_OUTPUT_TOKENS", "512")
	t.Setenv("CORS_ALLOWED_ORIGIN", "https://talktoben.ai")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.ChatProvider != ProviderOpenAI {
		t.Fatalf("ChatProvider = %q, want openai", cfg.ChatProvider)
	}
	if cfg.MaxOutputTokens != 512 {
		t.Fatalf("MaxOutputTokens = %d", cfg.MaxOutputTokens)
	}
}

func TestFromEnvRejectsOpenAIWithoutKey(t *testing.T) {
	t.Setenv("CHAT_PROVIDER", "openai")
	t.Setenv("OPENAI_API_KEY", "")
	_, err := FromEnv()
	if err == nil {
		t.Fatal("FromEnv() succeeded, want an error")
	}
}

func TestFromEnvRejectsBadProviderAndTokenBounds(t *testing.T) {
	t.Setenv("CHAT_PROVIDER", "anthropic")
	if _, err := FromEnv(); err == nil {
		t.Fatal("want provider error")
	}
	t.Setenv("CHAT_PROVIDER", "stub")
	t.Setenv("OPENAI_MAX_OUTPUT_TOKENS", "10")
	if _, err := FromEnv(); err == nil {
		t.Fatal("want token bound error")
	}
}

func TestFromEnvAddrWinsOverPort(t *testing.T) {
	t.Setenv("ADDR", "127.0.0.1:8081")
	t.Setenv("PORT", "9090")
	t.Setenv("CHAT_PROVIDER", "stub")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.Addr != "127.0.0.1:8081" {
		t.Fatalf("Addr = %q, want ADDR to win", cfg.Addr)
	}
}

func TestFromEnvJoinsDistinctOrigins(t *testing.T) {
	t.Setenv("CHAT_PROVIDER", "stub")
	t.Setenv("CORS_ALLOWED_ORIGIN", " https://talktoben.ai, https://angular.talktoben.ai,https://talktoben.ai ")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	const want = "https://talktoben.ai,https://angular.talktoben.ai"
	if cfg.CORSAllowedOrigin != want {
		t.Fatalf("CORSAllowedOrigin = %q, want %q", cfg.CORSAllowedOrigin, want)
	}
}

func TestFromEnvRejectsWildcardOrigin(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGIN", "*")
	t.Setenv("CHAT_PROVIDER", "stub")
	_, err := FromEnv()
	if err == nil {
		t.Fatal("FromEnv() succeeded, want an error for a wildcard origin")
	}
}

// clearEnv resets every variable FromEnv reads so each test starts clean.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"ADDR", "PORT", "CORS_ALLOWED_ORIGIN", "LOG_LEVEL", "LOG_FORMAT", "CHAT_PROVIDER",
		"OPENAI_API_KEY", "OPENAI_MODEL", "OPENAI_MAX_OUTPUT_TOKENS", "ASK_BEN_LOG_PATH",
		"ASK_BEN_WEBHOOK_URL", "CHAT_QUESTION_LOG_PATH", "CONTENT_S3_BUCKET", "CONTENT_DIR",
		"AWS_REGION", "AWS_DEFAULT_REGION", "RATE_LIMIT_TABLE",
	} {
		t.Setenv(k, "")
	}
}

func TestFromEnvDefaultsAndOverrides(t *testing.T) {
	clearEnv(t)
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.CORSAllowedOrigin != "http://localhost:3000" || cfg.AskBenLogPath != "data/ask-ben.jsonl" ||
		cfg.ChatQuestionLogPath != "data/chat-questions.jsonl" || cfg.AWSRegion != "us-east-2" ||
		cfg.LogLevel != slog.LevelInfo || cfg.LogJSON {
		t.Fatalf("defaults = %+v", cfg)
	}

	t.Setenv("PORT", "9090")
	t.Setenv("CORS_ALLOWED_ORIGIN", " https://talktoben.ai ")
	t.Setenv("LOG_FORMAT", "JSON")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("OPENAI_API_KEY", " sk-test ")
	t.Setenv("OPENAI_MODEL", " custom-model ")
	t.Setenv("ASK_BEN_LOG_PATH", " /tmp/ask.jsonl ")
	t.Setenv("ASK_BEN_WEBHOOK_URL", " https://hook.invalid ")
	t.Setenv("CHAT_QUESTION_LOG_PATH", " /tmp/q.jsonl ")
	t.Setenv("CONTENT_S3_BUCKET", " bucket ")
	t.Setenv("CONTENT_DIR", " /content ")
	t.Setenv("AWS_DEFAULT_REGION", " eu-west-1 ")
	t.Setenv("RATE_LIMIT_TABLE", " talktoben-rate-limit ")
	cfg, err = FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	want := Config{
		Addr:                ":9090",
		CORSAllowedOrigin:   "https://talktoben.ai",
		LogLevel:            slog.LevelDebug,
		LogJSON:             true,
		ChatProvider:        ProviderOpenAI,
		OpenAIAPIKey:        "sk-test",
		OpenAIModel:         "custom-model",
		MaxOutputTokens:     700,
		AskBenLogPath:       "/tmp/ask.jsonl",
		AskBenWebhookURL:    "https://hook.invalid",
		ChatQuestionLogPath: "/tmp/q.jsonl",
		ContentS3Bucket:     "bucket",
		ContentDir:          "/content",
		ContentPoll:         time.Minute,
		AWSRegion:           "eu-west-1",
		RateLimitTable:      "talktoben-rate-limit",
	}
	if cfg != want {
		t.Fatalf("cfg = %+v\nwant %+v", cfg, want)
	}

	t.Setenv("AWS_REGION", "ap-south-1")
	if cfg, _ = FromEnv(); cfg.AWSRegion != "ap-south-1" {
		t.Fatalf("AWSRegion = %q, want AWS_REGION to win", cfg.AWSRegion)
	}
}

func TestFromEnvErrors(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"wildcard origin", map[string]string{"CORS_ALLOWED_ORIGIN": "*"}, "explicit origin"},
		{"wildcard in a list", map[string]string{"CORS_ALLOWED_ORIGIN": "https://talktoben.ai,*"}, "explicit origin"},
		{"empty list entry", map[string]string{"CORS_ALLOWED_ORIGIN": "https://talktoben.ai,"}, "explicit origin"},
		{"bad provider", map[string]string{"CHAT_PROVIDER": "nope"}, "CHAT_PROVIDER must be"},
		{"openai without key", map[string]string{"CHAT_PROVIDER": "OpenAI"}, "OPENAI_API_KEY is required"},
		{"tokens not a number", map[string]string{"OPENAI_MAX_OUTPUT_TOKENS": "abc"}, "OPENAI_MAX_OUTPUT_TOKENS"},
		{"tokens too low", map[string]string{"OPENAI_MAX_OUTPUT_TOKENS": "63"}, "between 64 and 4096"},
		{"tokens too high", map[string]string{"OPENAI_MAX_OUTPUT_TOKENS": "4097"}, "between 64 and 4096"},
		{"bad log level", map[string]string{"LOG_LEVEL": "loud"}, "LOG_LEVEL"},
		{"poll not a number", map[string]string{"CONTENT_POLL_SECONDS": "soon"}, "CONTENT_POLL_SECONDS"},
		{"poll too short", map[string]string{"CONTENT_POLL_SECONDS": "5"}, "between 10 and 3600"},
		{"poll too long", map[string]string{"CONTENT_POLL_SECONDS": "7200"}, "between 10 and 3600"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			_, err := FromEnv()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("FromEnv() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}
