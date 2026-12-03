package knowledge

import (
	"strings"
	"testing"
	"testing/fstest"
)

// fixtureFiles returns synthetic notes for every ordered document.
func fixtureFiles() map[string]string {
	files := make(map[string]string, len(ordered))
	for _, name := range ordered {
		files[name] = "Fixture content for " + name + "\n"
	}
	return files
}

func fixtureFS() fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, body := range fixtureFiles() {
		fsys[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return fsys
}

func TestLoadFSIncludesOrderedDocuments(t *testing.T) {
	bundle, err := LoadFS(fixtureFS())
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
		if strings.HasSuffix(bundle.Documents[i].Content, "\n") {
			t.Fatalf("Documents[%d] content not trimmed", i)
		}
	}
}

func TestLoadFSMissingFile(t *testing.T) {
	fsys := fixtureFS()
	delete(fsys, "skills.md")
	_, err := LoadFS(fsys)
	if err == nil || !strings.Contains(err.Error(), "skills.md") {
		t.Fatalf("LoadFS() error = %v, want mention of skills.md", err)
	}
}

func TestLoadMapErrors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantErr string
	}{
		{"missing", func(m map[string]string) { delete(m, "persona.md") }, "persona.md is missing"},
		{"empty", func(m map[string]string) { m["summary.md"] = " \n\t" }, "summary.md is empty"},
		{"unexpected", func(m map[string]string) { m["extra.md"] = "x" }, "unexpected knowledge file extra.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := fixtureFiles()
			tt.mutate(files)
			_, err := LoadMap(files)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("LoadMap() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestSystemPromptContainsRulesAndDocuments(t *testing.T) {
	bundle, err := LoadMap(fixtureFiles())
	if err != nil {
		t.Fatalf("LoadMap() error = %v", err)
	}
	prompt := bundle.SystemPrompt()
	needles := []string{"AI representation", "Never invent employers", "# Approved public knowledge", "Leave a blank line before a list"}
	for _, name := range ordered {
		needles = append(needles, "## "+name, "Fixture content for "+name)
	}
	for _, need := range needles {
		if !strings.Contains(prompt, need) {
			t.Fatalf("system prompt missing %q", need)
		}
	}
	if strings.Contains(prompt, "[Placeholder]") {
		t.Fatal("system prompt still contains placeholder copy")
	}
}
