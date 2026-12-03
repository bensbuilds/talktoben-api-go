package profile

import (
	"encoding/json"
	"strings"
	"testing"
)

func validProfile() Profile {
	return Profile{
		Name:           "Benjamin",
		DisplayName:    "Ben",
		Headline:       "Engineer",
		Location:       "Somewhere",
		Summary:        "Summary",
		PhotoURL:       "/images/portrait.jpg",
		Disclosure:     "This is an AI.",
		FocusAreas:     []FocusArea{{Title: "Experience", Detail: "Detail"}},
		Skills:         []string{"Go"},
		Starters:       []string{"Hi?"},
		OpeningMessage: "Hello",
		Links:          Links{Email: "ben@example.invalid"},
	}
}

func TestParseValidProfile(t *testing.T) {
	raw, err := json.Marshal(validProfile())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if doc.Name != "Benjamin" || doc.Links.Email != "ben@example.invalid" {
		t.Fatalf("Parse() = %#v", doc)
	}
}

func TestParseRejectsInvalidJSON(t *testing.T) {
	if _, err := Parse([]byte(`{`)); err == nil {
		t.Fatal("Parse() succeeded, want JSON error")
	}
}

func TestValidateErrors(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Profile)
		want   string
	}{
		{"name", func(p *Profile) { p.Name = " " }, "name is empty"},
		{"displayName", func(p *Profile) { p.DisplayName = "" }, "displayName is empty"},
		{"headline", func(p *Profile) { p.Headline = "" }, "headline is empty"},
		{"location", func(p *Profile) { p.Location = "" }, "location is empty"},
		{"summary", func(p *Profile) { p.Summary = "" }, "summary is empty"},
		{"photoUrl", func(p *Profile) { p.PhotoURL = "" }, "photoUrl is empty"},
		{"disclosure", func(p *Profile) { p.Disclosure = "" }, "disclosure is empty"},
		{"no focus areas", func(p *Profile) { p.FocusAreas = nil }, "no focus areas"},
		{"incomplete title", func(p *Profile) { p.FocusAreas = []FocusArea{{Title: "", Detail: "d"}} }, "focus area 0 is incomplete"},
		{"incomplete detail", func(p *Profile) { p.FocusAreas = []FocusArea{{Title: "t", Detail: " "}} }, "focus area 0 is incomplete"},
		{"no skills", func(p *Profile) { p.Skills = nil }, "no skills"},
		{"empty skill", func(p *Profile) { p.Skills = []string{"Go", " "} }, "skill 1 is empty"},
		{"openingMessage", func(p *Profile) { p.OpeningMessage = "" }, "openingMessage is empty"},
		{"empty starter", func(p *Profile) { p.Starters = []string{""} }, "starter 0 is empty"},
		{"placeholder text", func(p *Profile) { p.Summary = "[Placeholder] x" }, "still contains placeholder"},
		{"placeholder in link", func(p *Profile) { p.Links.Website = "[Placeholder]" }, "still contains placeholder"},
		{"placeholder in project", func(p *Profile) {
			p.Projects = []Project{{ID: "site", Name: "Site", URL: "https://example.invalid", Summary: "[Placeholder]"}}
		}, "still contains placeholder"},
		{"incomplete project", func(p *Profile) {
			p.Projects = []Project{{ID: "site", Name: " ", URL: "https://example.invalid", Summary: "Summary"}}
		}, "project 0 is incomplete"},
		{"project url", func(p *Profile) {
			p.Projects = []Project{{ID: "site", Name: "Site", URL: "http://example.invalid", Summary: "Summary"}}
		}, "project 0 url must be https"},
		{"duplicate project id", func(p *Profile) {
			p.Projects = []Project{
				{ID: "site", Name: "Site", URL: "https://example.invalid", Summary: "Summary"},
				{ID: "site", Name: "Other", URL: "https://other.example.invalid", Summary: "Other"},
			}
		}, "project 1 duplicates an id"},
		{"duplicate project url", func(p *Profile) {
			p.Projects = []Project{
				{ID: "site", Name: "Site", URL: "https://Example.invalid/docs/", Summary: "Summary"},
				{ID: "other", Name: "Other", URL: "https://example.invalid/docs", Summary: "Other"},
			}
		}, "project 1 duplicates a url"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validProfile()
			tt.mutate(&p)
			err := p.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestParseKeepsProjects(t *testing.T) {
	p := validProfile()
	p.Projects = []Project{{
		ID:      "whoisben.dev",
		Name:    "whoisben.dev",
		URL:     "https://whoisben.dev",
		Summary: "Portfolio site.",
	}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(doc.Projects) != 1 || doc.Projects[0].URL != "https://whoisben.dev" {
		t.Fatalf("Projects = %#v", doc.Projects)
	}
}

func TestValidateAllowsPlaceholderWhenMarked(t *testing.T) {
	p := validProfile()
	p.Placeholder = true
	p.Summary = "[Placeholder] summary"
	if err := p.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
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
