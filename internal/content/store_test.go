package content

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// seqS3 serves a different manifest revision on each manifest read, so a
// test can simulate a sync landing between the two reads of one load.
type seqS3 struct {
	*fakeS3
	revs  []string
	calls int
}

func (s *seqS3) GetObject(ctx context.Context, in *s3.GetObjectInput, opts ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if in.Key != nil && *in.Key == manifestKey {
		rev := s.revs[min(s.calls, len(s.revs)-1)]
		s.calls++
		return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader(`{"revision":"` + rev + `"}`))}, nil
	}
	return s.fakeS3.GetObject(ctx, in, opts...)
}

// failLaterS3 lets the first manifest reads succeed, then fails a later one.
type failLaterS3 struct {
	*fakeS3
	failOn int
	calls  int
	err    error
}

func (s *failLaterS3) GetObject(ctx context.Context, in *s3.GetObjectInput, opts ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if in.Key != nil && *in.Key == manifestKey {
		s.calls++
		if s.calls >= s.failOn {
			return nil, s.err
		}
	}
	return s.fakeS3.GetObject(ctx, in, opts...)
}

func bucketWithRevision(rev string) *fakeS3 {
	f := fixtureBucket()
	f.objects[manifestKey] = `{"revision":"` + rev + `"}`
	return f
}

func testLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, nil))
}

func TestNewStoreServesInitialBundle(t *testing.T) {
	store := NewStore(Bundle{Revision: "r1", Source: "s3://x"})
	if got := store.Current(); got.Revision != "r1" || got.Source != "s3://x" {
		t.Fatalf("Current() = %+v", got)
	}
}

func TestLoadS3RecordsRevision(t *testing.T) {
	f := bucketWithRevision("abc123")
	b, err := loadS3With(t.Context(), f, "b")
	if err != nil {
		t.Fatalf("loadS3With() error = %v", err)
	}
	if b.Revision != "abc123" {
		t.Fatalf("Revision = %q, want abc123", b.Revision)
	}
}

func TestLoadS3WithoutManifestHasEmptyRevision(t *testing.T) {
	f := fixtureBucket()
	f.getErr[manifestKey] = &types.NoSuchKey{}
	b, err := loadS3With(t.Context(), f, "b")
	if err != nil {
		t.Fatalf("loadS3With() error = %v", err)
	}
	if b.Revision != "" {
		t.Fatalf("Revision = %q, want empty", b.Revision)
	}
}

func TestLoadS3FailsWhenRevisionChangesMidLoad(t *testing.T) {
	seq := &seqS3{fakeS3: fixtureBucket(), revs: []string{"r1", "r2"}}
	_, err := loadS3With(t.Context(), seq, "b")
	if err == nil || !strings.Contains(err.Error(), "changed while loading") {
		t.Fatalf("loadS3With() error = %v, want mid-load revision change", err)
	}
}

func TestReadRevisionErrors(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name    string
		mutate  func(f *fakeS3)
		wantErr string
	}{
		{"get fails", func(f *fakeS3) { f.getErr[manifestKey] = boom }, "boom"},
		{"invalid json", func(f *fakeS3) { f.objects[manifestKey] = "{" }, "parse manifest.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fixtureBucket()
			tt.mutate(f)
			_, err := readRevision(t.Context(), f, "b")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("readRevision() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadS3WithFailsWhenRevisionReadFails(t *testing.T) {
	t.Run("before load", func(t *testing.T) {
		f := fixtureBucket()
		f.getErr[manifestKey] = errors.New("throttled")
		_, err := loadS3With(t.Context(), f, "b")
		if err == nil || !strings.Contains(err.Error(), "throttled") {
			t.Fatalf("loadS3With() error = %v", err)
		}
	})
	t.Run("after load", func(t *testing.T) {
		client := &failLaterS3{fakeS3: bucketWithRevision("r1"), failOn: 2, err: errors.New("throttled")}
		_, err := loadS3With(t.Context(), client, "b")
		if err == nil || !strings.Contains(err.Error(), "throttled") {
			t.Fatalf("loadS3With() error = %v", err)
		}
	})
}

func TestReadRevisionTrimsWhitespace(t *testing.T) {
	f := bucketWithRevision("  rev-9  ")
	got, err := readRevision(t.Context(), f, "b")
	if err != nil || got != "rev-9" {
		t.Fatalf("readRevision() = %q, %v", got, err)
	}
}

func TestWatchRejectsBadConfig(t *testing.T) {
	store := NewStore(Bundle{})
	logger := testLogger(&bytes.Buffer{})
	if err := store.Watch(t.Context(), WatchConfig{Interval: 0, Logger: logger}); err == nil {
		t.Fatal("Watch() with zero interval should fail")
	}
	if err := store.Watch(t.Context(), WatchConfig{Interval: time.Second}); err == nil {
		t.Fatal("Watch() without logger should fail")
	}
}

func TestWatchReturnsClientError(t *testing.T) {
	prev := newS3Client
	newS3Client = func(context.Context, string) (s3API, error) { return nil, errors.New("no client") }
	t.Cleanup(func() { newS3Client = prev })
	store := NewStore(Bundle{})
	err := store.Watch(t.Context(), WatchConfig{Bucket: "b", Interval: time.Second, Logger: testLogger(&bytes.Buffer{})})
	if err == nil || !strings.Contains(err.Error(), "no client") {
		t.Fatalf("Watch() error = %v", err)
	}
}

func TestWatchStopsWhenContextCancelled(t *testing.T) {
	useFakeS3(t, bucketWithRevision("r1"))
	ctx, cancel := context.WithCancel(t.Context())
	store := NewStore(Bundle{})
	done := make(chan error, 1)
	go func() {
		done <- store.Watch(ctx, WatchConfig{Bucket: "b", Interval: time.Millisecond, Logger: testLogger(&bytes.Buffer{})})
	}()
	time.Sleep(10 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	if got := store.Current().Revision; got != "r1" {
		t.Fatalf("Revision = %q, want r1 after polling", got)
	}
}

func TestRefreshSwapsOnNewRevision(t *testing.T) {
	f := bucketWithRevision("r1")
	initial, err := loadS3With(t.Context(), f, "b")
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(initial)

	f.objects[manifestKey] = `{"revision":"r2"}`
	f.objects["knowledge/skills.md"] = "Updated skills note.\n"
	var logs bytes.Buffer
	store.refresh(t.Context(), f, WatchConfig{Bucket: "b", Logger: testLogger(&logs)})

	got := store.Current()
	if got.Revision != "r2" || got.Source != "s3://b" {
		t.Fatalf("after refresh: revision=%q source=%q", got.Revision, got.Source)
	}
	if !strings.Contains(logs.String(), "content reloaded") {
		t.Fatalf("missing reload log: %s", logs.String())
	}
}

func TestRefreshNoopOnSameRevision(t *testing.T) {
	f := bucketWithRevision("r1")
	initial, err := loadS3With(t.Context(), f, "b")
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(initial)
	f.objects["profile.json"] = "{" // would fail if a reload ran
	var logs bytes.Buffer
	store.refresh(t.Context(), f, WatchConfig{Bucket: "b", Logger: testLogger(&logs)})
	if got := store.Current().Revision; got != "r1" {
		t.Fatalf("Revision = %q, want r1", got)
	}
	if logs.Len() != 0 {
		t.Fatalf("unexpected logs: %s", logs.String())
	}
}

func TestRefreshKeepsLastGoodOnFailures(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(f *fakeS3)
		wantLog string
	}{
		{"manifest unreadable", func(f *fakeS3) { f.getErr[manifestKey] = errors.New("throttled") }, "content check failed"},
		{"new revision fails to load", func(f *fakeS3) {
			f.objects[manifestKey] = `{"revision":"r2"}`
			f.objects["profile.json"] = "{"
		}, "content reload failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := bucketWithRevision("r1")
			initial, err := loadS3With(t.Context(), f, "b")
			if err != nil {
				t.Fatal(err)
			}
			store := NewStore(initial)
			tt.mutate(f)
			var logs bytes.Buffer
			store.refresh(t.Context(), f, WatchConfig{Bucket: "b", Logger: testLogger(&logs)})
			if got := store.Current().Revision; got != "r1" {
				t.Fatalf("Revision = %q, want last good r1", got)
			}
			if !strings.Contains(logs.String(), tt.wantLog) {
				t.Fatalf("log = %s, want %q", logs.String(), tt.wantLog)
			}
		})
	}
}
