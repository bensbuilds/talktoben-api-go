// Package profile loads the public career profile served by the API.
// The JSON file is the source of truth. The website and any later client
// read it from GET /api/profile rather than keeping a second copy.
package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// FocusArea is one block of approved public career information.
type FocusArea struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// Project is a public site the chat may render as a card.
// The model never supplies these fields. A reply that contains the URL shows the card.
type Project struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Summary string `json:"summary"`
}

// Links are optional public contact destinations.
// Empty strings mean the channel is not published yet.
type Links struct {
	Email    string `json:"email"`
	LinkedIn string `json:"linkedin"`
	GitHub   string `json:"github"`
	Phone    string `json:"phone"`
	Website  string `json:"website"`
}

// AudienceMeta is set when GET /api/profile?for=… resolves a known overlay.
type AudienceMeta struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Company string `json:"company"`
}

// Profile is the public document. Placeholder stays true until the copy
// has been replaced with facts Benjamin has approved.
type Profile struct {
	Name           string        `json:"name"`
	DisplayName    string        `json:"displayName"`
	Headline       string        `json:"headline"`
	Location       string        `json:"location"`
	Summary        string        `json:"summary"`
	PhotoURL       string        `json:"photoUrl"`
	Disclosure     string        `json:"disclosure"`
	Placeholder    bool          `json:"placeholder"`
	FocusAreas     []FocusArea   `json:"focusAreas"`
	Skills         []string      `json:"skills"`
	Starters       []string      `json:"starters"`
	OpeningMessage string        `json:"openingMessage"`
	Links          Links         `json:"links"`
	Projects       []Project     `json:"projects,omitempty"`
	Audience       *AudienceMeta `json:"audience,omitempty"`
}

// Parse decodes and validates a profile document.
func Parse(data []byte) (Profile, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var doc Profile
	if err := dec.Decode(&doc); err != nil {
		return Profile{}, fmt.Errorf("parse profile: %w", err)
	}
	if err := doc.Validate(); err != nil {
		return Profile{}, err
	}
	return doc, nil
}

// Validate checks that the document is safe to publish.
// A profile marked final must not still contain placeholder copy.
func (p Profile) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("profile name is empty")
	}
	if strings.TrimSpace(p.DisplayName) == "" {
		return errors.New("profile displayName is empty")
	}
	if strings.TrimSpace(p.Headline) == "" {
		return errors.New("profile headline is empty")
	}
	if strings.TrimSpace(p.Location) == "" {
		return errors.New("profile location is empty")
	}
	if strings.TrimSpace(p.Summary) == "" {
		return errors.New("profile summary is empty")
	}
	if strings.TrimSpace(p.PhotoURL) == "" {
		return errors.New("profile photoUrl is empty")
	}
	if strings.TrimSpace(p.Disclosure) == "" {
		return errors.New("profile disclosure is empty")
	}
	if len(p.FocusAreas) == 0 {
		return errors.New("profile has no focus areas")
	}
	for i, area := range p.FocusAreas {
		if strings.TrimSpace(area.Title) == "" || strings.TrimSpace(area.Detail) == "" {
			return fmt.Errorf("profile focus area %d is incomplete", i)
		}
	}
	if len(p.Skills) == 0 {
		return errors.New("profile has no skills")
	}
	for i, skill := range p.Skills {
		if strings.TrimSpace(skill) == "" {
			return fmt.Errorf("profile skill %d is empty", i)
		}
	}
	if strings.TrimSpace(p.OpeningMessage) == "" {
		return errors.New("profile openingMessage is empty")
	}
	if err := validateProjects(p.Projects); err != nil {
		return err
	}
	for i, starter := range p.Starters {
		if strings.TrimSpace(starter) == "" {
			return fmt.Errorf("profile starter %d is empty", i)
		}
	}
	if !p.Placeholder && strings.Contains(p.text(), "[Placeholder]") {
		return errors.New("profile is marked final but still contains placeholder text")
	}
	return nil
}

func (p Profile) text() string {
	parts := []string{p.Name, p.DisplayName, p.Headline, p.Location, p.Summary, p.Disclosure, p.OpeningMessage}
	for _, area := range p.FocusAreas {
		parts = append(parts, area.Title, area.Detail)
	}
	parts = append(parts, p.Skills...)
	parts = append(parts, p.Starters...)
	parts = append(parts, p.Links.Email, p.Links.LinkedIn, p.Links.GitHub, p.Links.Phone, p.Links.Website)
	for _, project := range p.Projects {
		parts = append(parts, project.ID, project.Name, project.URL, project.Summary)
	}
	return strings.Join(parts, "\n")
}

func validateProjects(projects []Project) error {
	seenID := make(map[string]struct{}, len(projects))
	seenURL := make(map[string]struct{}, len(projects))
	for i, project := range projects {
		id := strings.TrimSpace(project.ID)
		name := strings.TrimSpace(project.Name)
		rawURL := strings.TrimSpace(project.URL)
		summary := strings.TrimSpace(project.Summary)
		if id == "" || name == "" || rawURL == "" || summary == "" {
			return fmt.Errorf("profile project %d is incomplete", i)
		}
		if _, ok := seenID[id]; ok {
			return fmt.Errorf("profile project %d duplicates an id", i)
		}
		seenID[id] = struct{}{}
		canonical, err := canonicalProjectURL(rawURL)
		if err != nil {
			return fmt.Errorf("profile project %d url must be https", i)
		}
		if _, ok := seenURL[canonical]; ok {
			return fmt.Errorf("profile project %d duplicates a url", i)
		}
		seenURL[canonical] = struct{}{}
	}
	return nil
}

// canonicalProjectURL returns host (with port) plus path, without a trailing slash.
func canonicalProjectURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return "", errors.New("url must be https")
	}
	return strings.ToLower(parsed.Host) + strings.TrimRight(parsed.EscapedPath(), "/"), nil
}
