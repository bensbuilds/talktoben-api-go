package content

import (
	"os"
	"path/filepath"
	"testing"
)

// LoadForTest loads the knowledge bundle for API package tests.
// Prefers CONTENT_DIR, then a sibling talktoben-knowledge checkout,
// then services/api/testdata/content.
func LoadForTest(t *testing.T) Bundle {
	t.Helper()
	b, err := LoadDir(resolveTestContentDir(t))
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	return b
}

func resolveTestContentDir(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("CONTENT_DIR"); dir != "" {
		return dir
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	candidates := []string{filepath.Join(wd, "testdata", "content")}
	// From services/api or nested package dirs, walk up to the monorepo root.
	dir := wd
	for i := 0; i < 6; i++ {
		sibling := filepath.Join(filepath.Dir(dir), "talktoben-knowledge")
		candidates = append(candidates, sibling)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "profile.json")); err == nil {
			abs, err := filepath.Abs(c)
			if err == nil {
				return abs
			}
			return c
		}
	}
	t.Fatal("set CONTENT_DIR or clone bensbuilds/talktoben-knowledge next to talktoben.ai")
	return ""
}
