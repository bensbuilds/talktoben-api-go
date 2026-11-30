package content

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// fakeS3 is an in-memory bucket with paginated listing and error injection.
type fakeS3 struct {
	objects  map[string]string
	pageSize int
	getErr   map[string]error
	listErr  map[string]error // keyed by prefix
	badBody  map[string]bool
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read boom") }

func (f *fakeS3) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	key := aws.ToString(in.Key)
	if err := f.getErr[key]; err != nil {
		return nil, err
	}
	if f.badBody[key] {
		return &s3.GetObjectOutput{Body: io.NopCloser(errReader{})}, nil
	}
	body, ok := f.objects[key]
	if !ok {
		return nil, errors.New("NoSuchKey")
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader([]byte(body)))}, nil
}

func (f *fakeS3) ListObjectsV2(_ context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	prefix := aws.ToString(in.Prefix)
	if err := f.listErr[prefix]; err != nil {
		return nil, err
	}
	var keys []string
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	// A "folder" placeholder is always listed and must be ignored by the loader.
	keys = append([]string{prefix}, keys...)

	start := 0
	if tok := aws.ToString(in.ContinuationToken); tok != "" {
		start, _ = strconv.Atoi(tok)
	}
	size := f.pageSize
	if size <= 0 {
		size = len(keys)
	}
	end := min(start+size, len(keys))

	out := &s3.ListObjectsV2Output{}
	for _, k := range keys[start:end] {
		out.Contents = append(out.Contents, types.Object{Key: aws.String(k)})
	}
	if start == 0 {
		out.Contents = append(out.Contents, types.Object{}) // nil key is skipped
	}
	if end < len(keys) {
		out.IsTruncated = aws.Bool(true)
		out.NextContinuationToken = aws.String(strconv.Itoa(end))
	}
	return out, nil
}

func fixtureBucket() *fakeS3 {
	objs := map[string]string{
		"profile.json":            FixtureProfileJSON,
		"audiences/example.json":  FixtureAudienceJSON,
		"audiences/README.txt":    "ignored: not json",
		"knowledge/ignored.txt":   "ignored: not markdown",
		"unrelated/other.json":    "{}",
		"knowledge/ignored.md.bk": "ignored",
	}
	for _, name := range FixtureKnowledgeNames {
		objs["knowledge/"+name] = "Synthetic fixture note for " + name + "\n"
	}
	return &fakeS3{
		objects:  objs,
		pageSize: 3,
		getErr:   map[string]error{},
		listErr:  map[string]error{},
		badBody:  map[string]bool{},
	}
}

func useFakeS3(t *testing.T, f *fakeS3) {
	t.Helper()
	prev := newS3Client
	newS3Client = func(context.Context, string) (s3API, error) { return f, nil }
	t.Cleanup(func() { newS3Client = prev })
}

func TestLoadFromS3(t *testing.T) {
	useFakeS3(t, fixtureBucket())
	b, err := Load(t.Context(), " my-bucket ", "us-east-2", "ignored-dir")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if b.Source != "s3://my-bucket" {
		t.Fatalf("Source = %q", b.Source)
	}
	if b.Profile.Name != "Benjamin" {
		t.Fatalf("Name = %q", b.Profile.Name)
	}
	if len(b.Knowledge.Documents) != len(FixtureKnowledgeNames) {
		t.Fatalf("documents = %d", len(b.Knowledge.Documents))
	}
	if _, ok := b.Audiences.Lookup("example"); !ok {
		t.Fatal("missing example audience")
	}
}

func TestLoadS3Errors(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name    string
		mutate  func(f *fakeS3)
		wantErr string
	}{
		{"profile get", func(f *fakeS3) { f.getErr["profile.json"] = boom }, "s3://b/profile.json"},
		{"profile body read", func(f *fakeS3) { f.badBody["profile.json"] = true }, "read s3://b/profile.json"},
		{"profile invalid", func(f *fakeS3) { f.objects["profile.json"] = "{" }, "parse profile"},
		{"list knowledge", func(f *fakeS3) { f.listErr["knowledge/"] = boom }, "list knowledge/"},
		{"get knowledge", func(f *fakeS3) { f.getErr["knowledge/skills.md"] = boom }, "knowledge/skills.md"},
		{"knowledge missing note", func(f *fakeS3) { delete(f.objects, "knowledge/skills.md") }, "skills.md is missing"},
		{"list audiences", func(f *fakeS3) { f.listErr["audiences/"] = boom }, "list audiences/"},
		{"get audience", func(f *fakeS3) { f.getErr["audiences/example.json"] = boom }, "audiences/example.json"},
		{"audience invalid", func(f *fakeS3) { f.objects["audiences/example.json"] = "{}" }, "audience example.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fixtureBucket()
			tt.mutate(f)
			useFakeS3(t, f)
			_, err := Load(t.Context(), "b", "", "")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadS3ClientError(t *testing.T) {
	prev := newS3Client
	newS3Client = func(context.Context, string) (s3API, error) { return nil, errors.New("no client") }
	t.Cleanup(func() { newS3Client = prev })
	if _, err := Load(t.Context(), "b", "", ""); err == nil || !strings.Contains(err.Error(), "no client") {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestDefaultNewS3Client(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_CONFIG_FILE", "")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "")
	client, err := newS3Client(t.Context(), " us-east-2 ")
	if err != nil || client == nil {
		t.Fatalf("newS3Client() = %v, %v", client, err)
	}
}

func TestDefaultNewS3ClientConfigError(t *testing.T) {
	// A bad AWS_PROFILE pointing at an empty config file fails config loading.
	cfg := t.TempDir() + "/config"
	mustWrite(t, cfg, "")
	t.Setenv("AWS_CONFIG_FILE", cfg)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", cfg)
	t.Setenv("AWS_PROFILE", "does-not-exist")
	if _, err := newS3Client(t.Context(), "us-east-2"); err == nil || !strings.Contains(err.Error(), "aws config") {
		t.Fatalf("newS3Client() error = %v, want aws config error", err)
	}
}
