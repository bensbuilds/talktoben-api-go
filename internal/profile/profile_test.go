package profile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadProfileFromKnowledgeRepo(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(knowledgeRoot(t), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if doc.Placeholder {
		t.Fatal("profile should not be marked placeholder after career facts are loaded")
	}
	if doc.Name != "Benjamin" {
		t.Fatalf("Name = %q, want Benjamin", doc.Name)
	}
	if doc.Headline != "Senior Software Engineer" {
		t.Fatalf("Headline = %q, want Senior Software Engineer", doc.Headline)
	}
	if doc.PhotoURL == "" {
		t.Fatal("PhotoURL should be set from whoisben.dev")
	}
	if doc.Links.Email == "" || doc.Links.LinkedIn == "" || doc.Links.GitHub == "" || doc.Links.Phone == "" {
		t.Fatal("contact links should be set from whoisben.dev")
	}
}

func knowledgeRoot(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("CONTENT_DIR"); dir != "" {
		return dir
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	sibling := filepath.Join(filepath.Dir(repoRoot), "talktoben-knowledge")
	if _, err := os.Stat(filepath.Join(sibling, "profile.json")); err == nil {
		return sibling
	}
	t.Fatal("set CONTENT_DIR or clone bensbuilds/talktoben-knowledge next to talktoben.ai")
	return ""
}

func TestParseRejectsFinalProfileThatStillHasPlaceholders(t *testing.T) {
	raw := []byte(`{
		"name": "Benjamin",
		"headline": "[Placeholder] Role",
		"summary": "Summary",
		"disclosure": "This is an AI.",
		"placeholder": false,
		"focusAreas": [{"title": "Experience", "detail": "Detail"}],
		"skills": ["Go"]
	}`)
	_, err := Parse(raw)
	if err == nil {
		t.Fatal("Parse() succeeded, want an error for final profile with placeholder text")
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	raw := []byte(`{
		"name": "Benjamin",
		"headline": "Engineer",
		"summary": "Summary",
		"disclosure": "This is an AI.",
		"placeholder": false,
		"focusAreas": [{"title": "Experience", "detail": "Detail"}],
		"skills": ["Go"],
		"employer": "Secret Co"
	}`)
	_, err := Parse(raw)
	if err == nil {
		t.Fatal("Parse() succeeded, want an error for an unknown field")
	}
}

func TestParseRejectsEmptyName(t *testing.T) {
	raw := []byte(`{
		"name": " ",
		"headline": "Engineer",
		"summary": "Summary",
		"disclosure": "This is an AI.",
		"placeholder": false,
		"focusAreas": [{"title": "Experience", "detail": "Detail"}],
		"skills": ["Go"]
	}`)
	_, err := Parse(raw)
	if err == nil {
		t.Fatal("Parse() succeeded, want an error for an empty name")
	}
}
