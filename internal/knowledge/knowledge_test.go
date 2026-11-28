package knowledge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadIncludesOrderedDocuments(t *testing.T) {
	bundle, err := LoadFS(os.DirFS(filepath.Join(knowledgeRoot(t), "knowledge")))
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	if len(bundle.Documents) != len(ordered) {
		t.Fatalf("got %d documents, want %d", len(bundle.Documents), len(ordered))
	}
	for i, name := range ordered {
		if bundle.Documents[i].Name != name {
			t.Fatalf("Documents[%d].Name = %q, want %q", i, bundle.Documents[i].Name, name)
		}
	}
}

func TestSystemPromptContainsRulesAndCareerFacts(t *testing.T) {
	bundle, err := LoadFS(os.DirFS(filepath.Join(knowledgeRoot(t), "knowledge")))
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	prompt := bundle.SystemPrompt()
	for _, need := range []string{
		"AI representation",
		"Never invent employers",
		"employment.md",
		"EarnIn",
		"TalkToBen",
		"site.md",
		"/files/Benjamin_Gregg_Resume.pdf",
		"greggbj@gmail.com",
	} {
		if !strings.Contains(prompt, need) {
			t.Fatalf("system prompt missing %q", need)
		}
	}
	if strings.Contains(prompt, "[Placeholder]") {
		t.Fatal("system prompt still contains placeholder copy")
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
