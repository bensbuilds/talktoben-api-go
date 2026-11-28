package config

import "testing"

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

func TestFromEnvRejectsWildcardOrigin(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGIN", "*")
	t.Setenv("CHAT_PROVIDER", "stub")
	_, err := FromEnv()
	if err == nil {
		t.Fatal("FromEnv() succeeded, want an error for a wildcard origin")
	}
}
