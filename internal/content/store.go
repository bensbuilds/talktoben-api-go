package content

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"
)

// Store holds the content bundle the API serves. Handlers read it on every
// request. Watch replaces it when the bucket manifest changes.
type Store struct {
	current atomic.Pointer[Bundle]
}

// NewStore wraps an initial bundle.
func NewStore(initial Bundle) *Store {
	s := &Store{}
	s.current.Store(&initial)
	return s
}

// Current returns the bundle in use right now.
func (s *Store) Current() Bundle {
	return *s.current.Load()
}

// WatchConfig configures background reloads from S3.
type WatchConfig struct {
	Bucket   string
	Region   string
	Interval time.Duration
	Logger   *slog.Logger
}

// Watch checks the manifest every Interval and reloads when its revision
// changes. A failed check or load keeps the last good bundle and logs the
// error. Watch returns when ctx is done, or early with an error if the S3
// client cannot be built.
func (s *Store) Watch(ctx context.Context, cfg WatchConfig) error {
	if cfg.Interval <= 0 {
		return errors.New("content poll interval must be positive")
	}
	if cfg.Logger == nil {
		return errors.New("content watch needs a logger")
	}
	client, err := newS3Client(ctx, cfg.Region)
	if err != nil {
		return err
	}
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.refresh(ctx, client, cfg)
		}
	}
}

// refresh loads a new bundle when the manifest revision differs from the one
// being served. It never replaces the bundle with a failed load.
func (s *Store) refresh(ctx context.Context, client s3API, cfg WatchConfig) {
	served := s.Current().Revision
	rev, err := readRevision(ctx, client, cfg.Bucket)
	if err != nil {
		cfg.Logger.Warn("content check failed; serving last good revision", "err", err, "revision", served)
		return
	}
	if rev == served {
		return
	}
	next, err := loadS3With(ctx, client, cfg.Bucket)
	if err != nil {
		cfg.Logger.Error("content reload failed; serving last good revision", "err", err, "revision", served)
		return
	}
	next.Source = "s3://" + cfg.Bucket
	s.current.Store(&next)
	cfg.Logger.Info("content reloaded", "revision", next.Revision, "previous_revision", served)
}
