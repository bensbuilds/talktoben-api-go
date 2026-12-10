package audience

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"talktoben.ai/services/api/internal/profile"
)

const exampleJSON = `{
	"id": "example",
	"label": "Example recruiting",
	"company": "Example Corp",
	"headline": "H",
	"summary": "S",
	"openingMessage": "Hi",
	"starters": ["One?", "Two?"],
	"guidance": "Lead with integrations."
}`

func TestLoadFS(t *testing.T) {
	fsys := fstest.MapFS{
		"example.json":  {Data: []byte(exampleJSON)},
		"README.md":     {Data: []byte("ignored")},
		"nested/x.json": {Data: []byte("ignored")},
	}
	catalog, err := LoadFS(fsys)
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	if catalog.Len() != 1 {
		t.Fatalf("Len() = %d, want 1", catalog.Len())
	}
	a, ok := catalog.Lookup(" example ")
	if !ok || a.Company != "Example Corp" {
		t.Fatalf("Lookup(example) = %#v, %v", a, ok)
	}
	if got := a.Meta(); got.ID != "example" || got.Label != "Example recruiting" || got.Company != "Example Corp" {
		t.Fatalf("Meta() = %#v", got)
	}
}

// brokenFS lists bad.json but fails to read it.
type brokenFS struct{ fstest.MapFS }

func (b brokenFS) ReadFile(name string) ([]byte, error) {
	if name == "bad.json" {
		return nil, errors.New("boom")
	}
	return b.MapFS.ReadFile(name)
}

// noDirFS fails every Open, including the root.
type noDirFS struct{}

func (noDirFS) Open(string) (fs.File, error) { return nil, errors.New("no dir") }

func TestLoadFSErrors(t *testing.T) {
	t.Run("read dir", func(t *testing.T) {
		_, err := LoadFS(noDirFS{})
		if err == nil || !strings.Contains(err.Error(), "read audience dir") {
			t.Fatalf("LoadFS() error = %v", err)
		}
	})
	t.Run("read file", func(t *testing.T) {
		_, err := LoadFS(brokenFS{fstest.MapFS{"bad.json": {Data: []byte("{}")}}})
		if err == nil || !strings.Contains(err.Error(), "read audience bad.json") {
			t.Fatalf("LoadFS() error = %v", err)
		}
	})
	t.Run("invalid doc", func(t *testing.T) {
		_, err := LoadFS(fstest.MapFS{"x.json": {Data: []byte("{}")}})
		if err == nil || !strings.Contains(err.Error(), "audience x.json") {
			t.Fatalf("LoadFS() error = %v", err)
		}
	})
}

func TestLoadMapErrors(t *testing.T) {
	t.Run("wrong filename", func(t *testing.T) {
		_, err := LoadMap(map[string][]byte{"other.json": []byte(exampleJSON)})
		if err == nil || !strings.Contains(err.Error(), "must be named example.json") {
			t.Fatalf("LoadMap() error = %v", err)
		}
	})
	t.Run("duplicate id", func(t *testing.T) {
		// Map iteration order is random; repeat so both branches are seen.
		sawDuplicate := false
		for i := 0; i < 200 && !sawDuplicate; i++ {
			_, err := LoadMap(map[string][]byte{
				"example.json": []byte(exampleJSON),
				"copy.json":    []byte(exampleJSON),
			})
			if err == nil {
				t.Fatal("LoadMap() succeeded, want error")
			}
			sawDuplicate = strings.Contains(err.Error(), "duplicate audience id")
		}
		if !sawDuplicate {
			t.Fatal("never saw duplicate audience id error")
		}
	})
	t.Run("parse failure", func(t *testing.T) {
		_, err := LoadMap(map[string][]byte{"a.json": []byte("nope")})
		if err == nil || !strings.Contains(err.Error(), "audience a.json") {
			t.Fatalf("LoadMap() error = %v", err)
		}
	})
}

func TestLookup(t *testing.T) {
	var zero Catalog
	if _, ok := zero.Lookup("example"); ok {
		t.Fatal("zero catalog Lookup = true")
	}
	catalog, err := LoadMap(map[string][]byte{"example.json": []byte(exampleJSON)})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "  ", "missing"} {
		if _, ok := catalog.Lookup(id); ok {
			t.Fatalf("Lookup(%q) = true", id)
		}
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

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{"bad json", `{`, "parse"},
		{"unknown field", `{"id":"x","extra":1}`, "parse"},
		{"bad id", `{"id":"X"}`, "invalid"},
		{"label", `{"id":"x","label":" "}`, "label is empty"},
		{"company", `{"id":"x","label":"L"}`, "company is empty"},
		{"guidance", `{"id":"x","label":"L","company":"C","openingMessage":"Hi","guidance":""}`, "guidance is empty"},
		{"opening", `{"id":"x","label":"L","company":"C","guidance":"G"}`, "openingMessage is empty"},
		{"starter", `{"id":"x","label":"L","company":"C","guidance":"G","openingMessage":"Hi","starters":["ok"," "]}`, "starter 1 is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.json))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Parse() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestApplyToProfileAndGuidance(t *testing.T) {
	base := profile.Profile{
		Name:           "Benjamin",
		Headline:       "Base headline",
		Summary:        "Base summary",
		OpeningMessage: "Base opening",
		Starters:       []string{"Base?"},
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
	if merged.Headline != "Custom headline" || merged.Summary != "Custom summary" {
		t.Fatalf("merged = %#v", merged)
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

	// Empty overlay fields leave the base profile intact.
	unchanged := Audience{Headline: " ", Summary: " ", OpeningMessage: " "}.ApplyToProfile(base)
	if unchanged.Headline != base.Headline || unchanged.Summary != base.Summary ||
		unchanged.OpeningMessage != base.OpeningMessage || len(unchanged.Starters) != 1 {
		t.Fatalf("unchanged = %#v", unchanged)
	}

	prompt := WithGuidance("base rules", a)
	for _, want := range []string{"Example Corp", "Lead with integrations.", "Do not invent", "base rules", "Default suggested questions"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q: %s", want, prompt)
		}
	}
}

func TestCatalogIncluding(t *testing.T) {
	catalog, err := LoadMap(map[string][]byte{"example.json": []byte(exampleJSON)})
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.Including(nil); got.Len() != catalog.Len() {
		t.Fatalf("empty extras len = %d", got.Len())
	}
	extra := Audience{
		ID: "role-aaa", Label: "L", Company: "C", OpeningMessage: "Hi", Guidance: "Focus.",
	}
	curated := Audience{
		ID: "example", Label: "Other", Company: "Other", OpeningMessage: "Hi", Guidance: "No.",
	}
	merged := catalog.Including([]Audience{extra, curated})
	if got, ok := merged.Lookup("example"); !ok || got.Company != "Example Corp" {
		t.Fatalf("curated = %+v %v", got, ok)
	}
	if _, ok := merged.Lookup("role-aaa"); !ok {
		t.Fatal("missing generated audience")
	}
	var empty Catalog
	if empty.Including([]Audience{extra}).Len() != 1 {
		t.Fatal("nil catalog")
	}
}
