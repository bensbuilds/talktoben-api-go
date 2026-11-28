package audience

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"talktoben.ai/services/api/internal/profile"
)

func TestLoadIncludesExample(t *testing.T) {
	catalog, err := LoadFS(os.DirFS(filepath.Join(knowledgeRoot(t), "audiences")))
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	if catalog.Len() == 0 {
		t.Fatal("LoadFS() returned an empty catalog")
	}
	a, ok := catalog.Lookup("example")
	if !ok {
		t.Fatal("Lookup(example) = false, want true")
	}
	if a.Company != "Example Corp" {
		t.Fatalf("Company = %q, want Example Corp", a.Company)
	}
}

func TestValidID(t *testing.T) {
	if !ValidID("example") || !ValidID("acme-corp") {
		t.Fatal("expected valid ids")
	}
	for _, id := range []string{"", "Example", "-acme", "a/b", strings.Repeat("a", 64)} {
		if ValidID(id) {
			t.Fatalf("ValidID(%q) = true, want false", id)
		}
	}
}

func TestParseRejectsBadDoc(t *testing.T) {
	_, err := Parse([]byte(`{"id":"x","label":"L","company":"C","openingMessage":"Hi","guidance":""}`))
	if err == nil {
		t.Fatal("Parse() succeeded, want empty guidance error")
	}
}

func TestApplyToProfileAndGuidance(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(knowledgeRoot(t), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := profile.Parse(raw)
	if err != nil {
		t.Fatalf("profile.Parse() error = %v", err)
	}
	a := Audience{
		ID:             "example",
		Label:          "Example recruiting",
		Company:        "Example Corp",
		Headline:       "Custom headline",
		Summary:        "Custom summary",
		OpeningMessage: "Custom opening for Example.",
		Starters:       []string{"One?", "Two?", "Three?"},
		Guidance:       "Lead with integrations.",
	}
	merged := a.ApplyToProfile(base)
	if merged.Headline != "Custom headline" {
		t.Fatalf("Headline = %q", merged.Headline)
	}
	if merged.Summary != "Custom summary" {
		t.Fatalf("Summary = %q", merged.Summary)
	}
	if merged.OpeningMessage != "Custom opening for Example." {
		t.Fatalf("OpeningMessage = %q", merged.OpeningMessage)
	}
	if len(merged.Starters) != 3 || merged.Starters[0] != "One?" {
		t.Fatalf("Starters = %#v", merged.Starters)
	}
	if merged.Name != base.Name {
		t.Fatalf("Name changed to %q", merged.Name)
	}

	prompt := WithGuidance("base rules", a)
	if !strings.Contains(prompt, "Example Corp") {
		t.Fatalf("prompt missing company: %s", prompt)
	}
	if !strings.Contains(prompt, "Lead with integrations.") {
		t.Fatalf("prompt missing guidance: %s", prompt)
	}
	if !strings.Contains(prompt, "Do not invent") {
		t.Fatalf("prompt missing safety line: %s", prompt)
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
