package content

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureDir writes the synthetic content tree into a fresh temp dir.
func fixtureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	WriteFixture(t, dir)
	return dir
}

func TestLoadDir(t *testing.T) {
	b, err := LoadDir(fixtureDir(t))
	if err != nil {
		t.Fatalf("LoadDir() error = %v", err)
	}
	if b.Profile.Name != "Benjamin" {
		t.Fatalf("Name = %q", b.Profile.Name)
	}
	if len(b.Knowledge.Documents) != len(FixtureKnowledgeNames) {
		t.Fatalf("documents = %d, want %d", len(b.Knowledge.Documents), len(FixtureKnowledgeNames))
	}
	if _, ok := b.Audiences.Lookup("example"); !ok {
		t.Fatal("expected example audience")
	}
}

func TestLoadDirErrors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(t *testing.T, dir string)
		wantErr string
	}{
		{"missing profile", func(t *testing.T, dir string) {
			mustRemove(t, filepath.Join(dir, "profile.json"))
		}, "read profile.json"},
		{"invalid profile", func(t *testing.T, dir string) {
			mustWrite(t, filepath.Join(dir, "profile.json"), "{")
		}, "parse profile"},
		{"missing knowledge note", func(t *testing.T, dir string) {
			mustRemove(t, filepath.Join(dir, "knowledge", "skills.md"))
		}, "skills.md"},
		{"missing audiences dir", func(t *testing.T, dir string) {
			mustRemove(t, filepath.Join(dir, "audiences", "example.json"))
			mustRemove(t, filepath.Join(dir, "audiences"))
		}, "audience"},
		{"invalid audience", func(t *testing.T, dir string) {
			mustWrite(t, filepath.Join(dir, "audiences", "example.json"), "{}")
		}, "audience example.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := fixtureDir(t)
			tt.mutate(t, dir)
			_, err := LoadDir(dir)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("LoadDir() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadDirAbsError(t *testing.T) {
	prev := absPath
	absPath = func(string) (string, error) { return "", errors.New("no cwd") }
	t.Cleanup(func() { absPath = prev })
	if _, err := LoadDir("whatever"); err == nil || !strings.Contains(err.Error(), "content dir") {
		t.Fatalf("LoadDir() error = %v", err)
	}
}

func TestLoadFromDirectory(t *testing.T) {
	dir := fixtureDir(t)
	b, err := Load(t.Context(), "  ", "", "  "+dir+"  ")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if b.Source != dir {
		t.Fatalf("Source = %q, want %q", b.Source, dir)
	}
}

func TestLoadDirError(t *testing.T) {
	_, err := Load(t.Context(), "", "", filepath.Join(t.TempDir(), "missing"))
	if err == nil {
		t.Fatal("Load() succeeded for missing dir")
	}
}

func TestLoadDefaultsToCONTENTDIRWhenArgBlank(t *testing.T) {
	dir := fixtureDir(t)
	t.Setenv("CONTENT_DIR", dir)
	b, err := Load(t.Context(), "", "", "")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if b.Source != dir {
		t.Fatalf("Source = %q, want %q", b.Source, dir)
	}
}

func TestLoadDefaultsToTestdataContent(t *testing.T) {
	t.Setenv("CONTENT_DIR", "")
	cwd := t.TempDir()
	WriteFixture(t, filepath.Join(cwd, "testdata", "content"))
	t.Chdir(cwd)

	b, err := Load(t.Context(), "", "", "")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if want := filepath.Join("testdata", "content"); b.Source != want {
		t.Fatalf("Source = %q, want %q", b.Source, want)
	}
}

func TestLoadWithoutAnySourceFails(t *testing.T) {
	t.Setenv("CONTENT_DIR", "")
	t.Chdir(t.TempDir())
	_, err := Load(t.Context(), "", "", "")
	if err == nil || !strings.Contains(err.Error(), "CONTENT_S3_BUCKET or CONTENT_DIR") {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestDefaultContentDirSiblingCheckout(t *testing.T) {
	t.Setenv("CONTENT_DIR", "")
	root := t.TempDir()
	WriteFixture(t, filepath.Join(root, "talktoben-knowledge"))
	cwd := filepath.Join(root, "talktoben-api-go", "internal", "content")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	got := defaultContentDir()
	if got == "" || filepath.Base(got) != "talktoben-knowledge" {
		t.Fatalf("defaultContentDir() = %q, want sibling talktoben-knowledge", got)
	}
}

func TestDefaultContentDirStandaloneRepoRoot(t *testing.T) {
	t.Setenv("CONTENT_DIR", "")
	root := t.TempDir()
	WriteFixture(t, filepath.Join(root, "talktoben-knowledge"))
	repo := filepath.Join(root, "talktoben-api-go")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	got := defaultContentDir()
	want := filepath.Join(root, "talktoben-knowledge")
	gotInfo, errGot := os.Stat(got)
	wantInfo, errWant := os.Stat(want)
	if errGot != nil || errWant != nil || !os.SameFile(gotInfo, wantInfo) {
		t.Fatalf("defaultContentDir() = %q, want %q", got, want)
	}
}

func TestDefaultContentDirNone(t *testing.T) {
	t.Setenv("CONTENT_DIR", "")
	t.Chdir(t.TempDir())
	if got := defaultContentDir(); got != "" {
		t.Fatalf("defaultContentDir() = %q, want empty", got)
	}
}

func TestResolveTestContentDir(t *testing.T) {
	t.Run("env wins", func(t *testing.T) {
		t.Setenv("CONTENT_DIR", "/somewhere")
		if got := resolveTestContentDir(t); got != "/somewhere" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("fixture fallback", func(t *testing.T) {
		t.Setenv("CONTENT_DIR", "")
		b := LoadForTest(t)
		if b.Profile.Name != "Benjamin" || b.Audiences.Len() != 1 {
			t.Fatalf("bundle = %+v", b)
		}
	})
}

// recordingT satisfies fataler and panics from Fatalf to mimic t.FailNow.
type recordingT struct{ msg string }

type fatalSignal struct{}

func (r *recordingT) Helper() {}
func (r *recordingT) Fatalf(format string, args ...any) {
	r.msg = format
	panic(fatalSignal{})
}

func expectFatal(t *testing.T, f func(rt *recordingT)) *recordingT {
	t.Helper()
	rt := &recordingT{}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(fatalSignal); !ok {
				panic(r)
			}
			return
		}
		t.Fatal("expected Fatalf to be called")
	}()
	f(rt)
	return rt
}

func TestLoadBundleFatalOnError(t *testing.T) {
	rt := expectFatal(t, func(rt *recordingT) {
		loadBundle(rt, filepath.Join(t.TempDir(), "nope"))
	})
	_ = rt
}

func TestWriteFixtureFatalOnError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	mustWrite(t, blocker, "x")

	t.Run("mkdir fails", func(t *testing.T) {
		// A regular file in the path makes MkdirAll fail.
		expectFatal(t, func(rt *recordingT) { writeFixture(rt, filepath.Join(blocker, "sub")) })
	})
	t.Run("write fails", func(t *testing.T) {
		dir := t.TempDir()
		// A directory where profile.json should be makes WriteFile fail.
		if err := os.Mkdir(filepath.Join(dir, "profile.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		expectFatal(t, func(rt *recordingT) { writeFixture(rt, dir) })
	})
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRemove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
