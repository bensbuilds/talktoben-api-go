package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"talktoben.ai/services/api/internal/ai"
	"talktoben.ai/services/api/internal/askben"
	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/chat"
	"talktoben.ai/services/api/internal/config"
	"talktoben.ai/services/api/internal/content"
	"talktoben.ai/services/api/internal/qlog"
	"talktoben.ai/services/api/internal/ratelimit"
	"talktoben.ai/services/api/internal/roleoverlay"
	"talktoben.ai/services/api/internal/server"
)

func main() {
	loadDotEnv()
	cfg, err := config.FromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	logger := newLogger(os.Stderr, cfg)
	bundle, err := content.Load(context.Background(), cfg.ContentS3Bucket, cfg.AWSRegion, cfg.ContentDir)
	if err != nil {
		logger.Error("load content", "err", err)
		os.Exit(1)
	}
	store := content.NewStore(bundle)
	overlays := roleoverlay.NewStore()
	completer, err := newCompleter(cfg, store, overlays)
	if err != nil {
		logger.Error("chat provider", "err", err)
		os.Exit(1)
	}
	askBen, err := askben.NewStore(cfg.AskBenLogPath, cfg.AskBenWebhookURL)
	if err != nil {
		logger.Error("ask ben store", "err", err)
		os.Exit(1)
	}
	questions, err := qlog.NewStore(cfg.ChatQuestionLogPath)
	if err != nil {
		logger.Error("chat question log", "err", err)
		os.Exit(1)
	}
	logger.Info("chat provider ready",
		"provider", cfg.ChatProvider,
		"model", cfg.OpenAIModel,
		"max_output_tokens", cfg.MaxOutputTokens,
		"content_source", bundle.Source,
		"content_revision", bundle.Revision,
		"audiences", bundle.Audiences.Len(),
		"ask_ben_log", askBen.Path(),
		"ask_ben_webhook", cfg.AskBenWebhookURL != "",
		"chat_question_log", questions.Path(),
		"rate_limit_table", cfg.RateLimitTable,
	)
	if err := serve(logger, cfg, store, completer, askBen, questions, overlays); err != nil {
		logger.Error("server", "err", err)
		os.Exit(1)
	}
}

func newLogger(w io.Writer, cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	var handler slog.Handler = slog.NewTextHandler(w, opts)
	if cfg.LogJSON {
		handler = slog.NewJSONHandler(w, opts)
	}
	return slog.New(handler)
}

func newCompleter(cfg config.Config, store *content.Store, overlays *roleoverlay.Store) (chat.Completer, error) {
	switch cfg.ChatProvider {
	case config.ProviderStub:
		return chat.StubCompleter{}, nil
	case config.ProviderOpenAI:
		return ai.NewOpenAI(ai.OpenAIConfig{
			APIKey:          cfg.OpenAIAPIKey,
			Model:           cfg.OpenAIModel,
			Source:          contentSource(store, overlays),
			MaxOutputTokens: cfg.MaxOutputTokens,
		})
	default:
		return nil, fmt.Errorf("unsupported chat provider %q", cfg.ChatProvider)
	}
}

// contentSource adapts the store to the completer's per-request lookup.
func contentSource(store *content.Store, overlays *roleoverlay.Store) ai.ContentSource {
	return func() (string, audience.Catalog) {
		current := store.Current()
		return current.Knowledge.SystemPrompt(), current.Audiences.Including(overlays.List())
	}
}

func serve(
	logger *slog.Logger,
	cfg config.Config,
	store *content.Store,
	completer chat.Completer,
	askBen *askben.Store,
	questions *qlog.Store,
	overlays *roleoverlay.Store,
) error {
	// Interrupt is Ctrl+C in a terminal. SIGTERM is what a process manager
	// sends before it kills the process. Either one cancels ctx, which starts
	// a graceful shutdown of the HTTP server and the content watcher.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.ContentS3Bucket != "" {
		go func() {
			err := store.Watch(ctx, content.WatchConfig{
				Bucket:   cfg.ContentS3Bucket,
				Region:   cfg.AWSRegion,
				Interval: cfg.ContentPoll,
				Logger:   logger,
			})
			if err != nil {
				logger.Error("content watch stopped", "err", err)
			}
		}()
	}

	api := server.New(logger, store, cfg.CORSAllowedOrigin, completer, askBen, questions)
	api.SetOverlayStore(overlays)
	if cfg.RateLimitTable != "" {
		limiter, err := ratelimit.Open(ctx, cfg.AWSRegion, cfg.RateLimitTable)
		if err != nil {
			return fmt.Errorf("rate limit: %w", err)
		}
		api.SetLimiter(limiter)
	}

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		// ReadTimeout bounds how long the server waits for the request
		// itself. It does not cut off the response. WriteTimeout stays
		// unset so a streaming reply can stay open.
		ReadTimeout: 10 * time.Second,
		IdleTimeout: 60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.Addr, "cors_origin", cfg.CORSAllowedOrigin)
		err := httpServer.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
}

// loadDotEnv pulls local secrets from .env without overriding real process env.
// Missing files are fine — production can still inject OPENAI_API_KEY directly.
func loadDotEnv() {
	candidates := []string{".env"}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), ".env"))
	}
	for _, path := range candidates {
		if err := godotenv.Load(path); err == nil {
			return
		}
	}
}
