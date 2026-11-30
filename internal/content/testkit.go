package content

import (
	"os"
	"path/filepath"
	"testing"
)

// FixtureKnowledgeNames lists the knowledge notes the loader requires, in order.
var FixtureKnowledgeNames = []string{
	"persona.md",
	"summary.md",
	"site.md",
	"personal.md",
	"employment.md",
	"skills.md",
	"projects.md",
	"engineering.md",
	"interview.md",
	"interests.md",
}

// FixtureProfileJSON is a synthetic, publishable profile document.
// It contains no real biography or contact details.
const FixtureProfileJSON = `{
  "name": "Benjamin",
  "displayName": "Ben",
  "headline": "Fixture Engineer",
  "location": "Testville",
  "summary": "Synthetic profile used only by automated tests.",
  "photoUrl": "/images/fixture.jpg",
  "disclosure": "You are talking with an AI representation of Benjamin.",
  "placeholder": false,
  "focusAreas": [{"title": "Fixture", "detail": "Synthetic focus area."}],
  "skills": ["Go"],
  "starters": ["Tell me about the fixture."],
  "openingMessage": "Hello from the fixture.",
  "links": {"email": "", "linkedin": "", "github": "", "phone": "", "website": ""}
}`

// FixtureAudienceJSON is a synthetic audience overlay with id "example".
const FixtureAudienceJSON = `{
  "id": "example",
  "label": "Example Corp recruiting",
  "company": "Example Corp",
  "headline": "Fixture headline for Example Corp",
  "summary": "Fixture summary for Example Corp.",
  "openingMessage": "Hello - this chat is tuned for Example Corp recruiting.",
  "starters": ["First?", "Second?", "Third?"],
  "guidance": "Fixture guidance. Do not invent facts."
}`

// WriteFixture writes a complete synthetic content tree (profile.json,
// knowledge/*.md, audiences/example.json) under dir. Nothing here is real
// biography; it exists so tests never depend on the private knowledge repo.
func WriteFixture(t testing.TB, dir string) {
	t.Helper()
	writeFixture(t, dir)
}

// fataler is the part of testing.TB the fixture helpers need.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func writeFixture(t fataler, dir string) {
	t.Helper()
	write := func(rel, body string) {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	write("profile.json", FixtureProfileJSON)
	for _, name := range FixtureKnowledgeNames {
		write("knowledge/"+name, "Synthetic fixture note for "+name+".\n")
	}
	write("audiences/example.json", FixtureAudienceJSON)
}

// LoadForTest loads the knowledge bundle for API package tests.
// It uses CONTENT_DIR when set; otherwise it loads a synthetic fixture
// written to a temporary directory.
func LoadForTest(t *testing.T) Bundle {
	t.Helper()
	return loadBundle(t, resolveTestContentDir(t))
}

func loadBundle(t fataler, dir string) Bundle {
	t.Helper()
	b, err := LoadDir(dir)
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
	dir := t.TempDir()
	WriteFixture(t, dir)
	return dir
}
