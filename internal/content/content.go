// Package content loads TalkToBen profile, knowledge notes, and audience
// overlays from a private S3 bucket or a local directory (talktoben-knowledge).
package content

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"talktoben.ai/services/api/internal/audience"
	"talktoben.ai/services/api/internal/knowledge"
	"talktoben.ai/services/api/internal/profile"
)

// Bundle is everything the API needs from the knowledge store.
type Bundle struct {
	Profile   profile.Profile
	Knowledge knowledge.Bundle
	Audiences audience.Catalog
	Source    string
	// Revision is the manifest revision the bundle was read from. Local
	// directory loads leave it empty.
	Revision string
}

// Load reads CONTENT_S3_BUCKET (preferred) or CONTENT_DIR.
func Load(ctx context.Context, bucket, region, contentDir string) (Bundle, error) {
	bucket = strings.TrimSpace(bucket)
	contentDir = strings.TrimSpace(contentDir)
	if bucket != "" {
		b, err := loadS3(ctx, bucket, region)
		if err != nil {
			return Bundle{}, err
		}
		b.Source = "s3://" + bucket
		return b, nil
	}
	if contentDir == "" {
		contentDir = defaultContentDir()
	}
	if contentDir == "" {
		return Bundle{}, fmt.Errorf("set CONTENT_S3_BUCKET or CONTENT_DIR (clone bensbuilds/talktoben-knowledge)")
	}
	b, err := LoadDir(contentDir)
	if err != nil {
		return Bundle{}, err
	}
	b.Source = contentDir
	return b, nil
}

// absPath resolves a directory to an absolute path. Tests replace it to
// exercise the failure branch, which filepath.Abs only hits when the working
// directory is unavailable.
var absPath = filepath.Abs

// LoadDir reads profile.json, knowledge/*.md, and audiences/*.json from dir.
func LoadDir(dir string) (Bundle, error) {
	root, err := absPath(dir)
	if err != nil {
		return Bundle{}, fmt.Errorf("content dir: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "profile.json"))
	if err != nil {
		return Bundle{}, fmt.Errorf("read profile.json: %w", err)
	}
	doc, err := profile.Parse(raw)
	if err != nil {
		return Bundle{}, err
	}
	knowFS := os.DirFS(filepath.Join(root, "knowledge"))
	bundle, err := knowledge.LoadFS(knowFS)
	if err != nil {
		return Bundle{}, err
	}
	audFS := os.DirFS(filepath.Join(root, "audiences"))
	catalog, err := audience.LoadFS(audFS)
	if err != nil {
		return Bundle{}, err
	}
	return Bundle{Profile: doc, Knowledge: bundle, Audiences: catalog}, nil
}

// defaultContentDir returns the first candidate that contains profile.json, or
// "" when none does. Candidates are checked in order, so an earlier match wins.
func defaultContentDir() string {
	candidates := []string{
		os.Getenv("CONTENT_DIR"),
		filepath.Join("..", "..", "..", "talktoben-knowledge"),
		filepath.Join("testdata", "content"),
	}
	// The relative candidates above already resolve from the working directory.
	// Only the paths that climb fewer levels are added here.
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "..", "..", "talktoben-knowledge"),
		)
		// services/api -> repo root -> sibling
		repoRoot := filepath.Clean(filepath.Join(wd, "..", ".."))
		candidates = append(candidates, filepath.Join(filepath.Dir(repoRoot), "talktoben-knowledge"))
		// Standalone checkout: talktoben-knowledge beside this repo's root.
		candidates = append(candidates, filepath.Join(wd, "..", "talktoben-knowledge"))
	}
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, "profile.json")); err == nil {
			return c
		}
	}
	return ""
}
