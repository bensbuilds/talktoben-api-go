// Package audience loads optional recruiter/company overlays that bias
// chat emphasis and profile starters without inventing new biography.
package audience

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"talktoben.ai/services/api/internal/profile"
)

// Meta is the public slice of an audience returned on the profile.
type Meta struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Company string `json:"company"`
}

// Audience is one recruiter/company lens.
type Audience struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Company        string   `json:"company"`
	Headline       string   `json:"headline"`
	Summary        string   `json:"summary"`
	OpeningMessage string   `json:"openingMessage"`
	Starters       []string `json:"starters"`
	Guidance       string   `json:"guidance"`
}

// Catalog is the set of known audiences keyed by id.
type Catalog struct {
	byID map[string]Audience
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// ValidID reports whether s is a well-formed audience id.
func ValidID(s string) bool {
	return idPattern.MatchString(s)
}

// LoadFS reads every JSON file from an fs.FS rooted at the audiences directory.
func LoadFS(fsys fs.FS) (Catalog, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return Catalog{}, fmt.Errorf("read audience dir: %w", err)
	}
	raw := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			return Catalog{}, fmt.Errorf("read audience %s: %w", entry.Name(), err)
		}
		raw[entry.Name()] = b
	}
	return LoadMap(raw)
}

// LoadMap validates audience documents keyed by filename.
func LoadMap(files map[string][]byte) (Catalog, error) {
	byID := make(map[string]Audience, len(files))
	for name, data := range files {
		doc, err := Parse(data)
		if err != nil {
			return Catalog{}, fmt.Errorf("audience %s: %w", name, err)
		}
		if _, exists := byID[doc.ID]; exists {
			return Catalog{}, fmt.Errorf("duplicate audience id %q", doc.ID)
		}
		wantName := doc.ID + ".json"
		if name != wantName {
			return Catalog{}, fmt.Errorf("audience file %s must be named %s", name, wantName)
		}
		byID[doc.ID] = doc
	}
	return Catalog{byID: byID}, nil
}

// Parse decodes and validates one audience document.
func Parse(data []byte) (Audience, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var doc Audience
	if err := dec.Decode(&doc); err != nil {
		return Audience{}, fmt.Errorf("parse: %w", err)
	}
	if err := doc.Validate(); err != nil {
		return Audience{}, err
	}
	return doc, nil
}

// Validate checks required fields.
func (a Audience) Validate() error {
	if !ValidID(a.ID) {
		return fmt.Errorf("id %q is invalid (use lowercase letters, digits, hyphens)", a.ID)
	}
	if strings.TrimSpace(a.Label) == "" {
		return fmt.Errorf("label is empty")
	}
	if strings.TrimSpace(a.Company) == "" {
		return fmt.Errorf("company is empty")
	}
	if strings.TrimSpace(a.Guidance) == "" {
		return fmt.Errorf("guidance is empty")
	}
	if strings.TrimSpace(a.OpeningMessage) == "" {
		return fmt.Errorf("openingMessage is empty")
	}
	for i, starter := range a.Starters {
		if strings.TrimSpace(starter) == "" {
			return fmt.Errorf("starter %d is empty", i)
		}
	}
	return nil
}

// Including returns a catalog that keeps curated audiences and adds extras it does not already have.
func (c Catalog) Including(extras []Audience) Catalog {
	if len(extras) == 0 {
		return c
	}
	next := make(map[string]Audience, len(c.byID)+len(extras))
	for id, doc := range c.byID {
		next[id] = doc
	}
	for _, extra := range extras {
		if _, exists := next[extra.ID]; exists {
			continue
		}
		next[extra.ID] = extra
	}
	return Catalog{byID: next}
}

// Lookup returns an audience by id.
func (c Catalog) Lookup(id string) (Audience, bool) {
	id = strings.TrimSpace(id)
	if id == "" || c.byID == nil {
		return Audience{}, false
	}
	a, ok := c.byID[id]
	return a, ok
}

// Len returns how many audiences are loaded.
func (c Catalog) Len() int {
	return len(c.byID)
}

// Meta returns the public identity fields.
func (a Audience) Meta() Meta {
	return Meta{ID: a.ID, Label: a.Label, Company: a.Company}
}

// ApplyToProfile returns a copy of p with optional headline/summary/starters
// and opening message from the audience. Core identity fields stay on the base profile.
func (a Audience) ApplyToProfile(p profile.Profile) profile.Profile {
	out := p
	if h := strings.TrimSpace(a.Headline); h != "" {
		out.Headline = h
	}
	if s := strings.TrimSpace(a.Summary); s != "" {
		out.Summary = s
	}
	if msg := strings.TrimSpace(a.OpeningMessage); msg != "" {
		out.OpeningMessage = msg
	}
	if len(a.Starters) > 0 {
		out.Starters = append([]string(nil), a.Starters...)
	}
	return out
}

// WithGuidance appends audience instructions to a base system prompt.
// Guidance may only re-rank approved facts; it must not invent biography.
func WithGuidance(basePrompt string, a Audience) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(basePrompt))
	b.WriteString("\n\n# Audience overlay\n")
	b.WriteString("This visitor is viewing a link tailored for ")
	b.WriteString(strings.TrimSpace(a.Company))
	b.WriteString(" (")
	b.WriteString(strings.TrimSpace(a.Label))
	b.WriteString(").\n")
	b.WriteString("Use the guidance below only to prioritize and frame answers from the approved public knowledge above.\n")
	b.WriteString("Do not invent employers, titles, projects, metrics, or personal details to fit the company.\n")
	b.WriteString("If the notes do not support a claim the company might want to hear, say so in the usual unknown style.\n\n")
	b.WriteString(strings.TrimSpace(a.Guidance))
	b.WriteString("\n\n")
	b.WriteString("Default suggested questions on this page are about experience, tech stack, and what's next. ")
	b.WriteString("Answer those, and other general career questions, from the approved notes, but lead with what this role cares about and say how it relates, including an honest gap. ")
	b.WriteString("Personal questions stay personal. Do not give the unscoped site-wide version of a career answer.\n")
	b.WriteString("Lead with professional experience. When a technology the role cares about also appears in an approved side project, mention that work after the professional experience and describe it as dabbling or a public project, not as expertise. ")
	b.WriteString("Do not leave it out because it is not the main production stack, and do not make the side project the main story.\n")
	return b.String()
}
