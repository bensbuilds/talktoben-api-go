// Package roleoverlay turns a public job-posting URL into an audience overlay.
// The overlay re-ranks approved facts. It does not add biography.
package roleoverlay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"talktoben.ai/services/api/internal/audience"
)

const (
	maxURLBytes     = 2000
	maxPostingBytes = 1 << 20
	maxRedirects    = 3
	minPostingRunes = 40
	maxTitleRunes   = 140
	maxExcerptRunes = 1200
	fetchTimeout    = 20 * time.Second
)

// Visitor-facing failures. Handlers may show these strings.
var (
	ErrInvalidURL  = errors.New("url must be an https link")
	ErrPrivateHost = errors.New("url host is not public")
	ErrFetch       = errors.New("the posting could not be fetched")
	ErrNotPosting  = errors.New("that page did not include a job posting")
)

// Step is one progress update for the creation page.
type Step struct {
	Step  string `json:"step"`
	Label string `json:"label"`
}

// Store keeps generated overlays for profile and chat lookups.
// Curated audiences stay in the content bundle and win on the same id.
type Store struct {
	mu   sync.RWMutex
	byID map[string]audience.Audience
}

// NewStore returns an empty overlay store.
func NewStore() *Store {
	return &Store{byID: map[string]audience.Audience{}}
}

// Put saves an overlay, replacing any earlier one with the same id.
func (s *Store) Put(doc audience.Audience) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[doc.ID] = doc
}

// Lookup returns a generated overlay by id.
func (s *Store) Lookup(id string) (audience.Audience, bool) {
	if s == nil {
		return audience.Audience{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, ok := s.byID[strings.TrimSpace(id)]
	return doc, ok
}

// List returns the generated overlays. A curated catalog can add the ones it does not already have.
func (s *Store) List() []audience.Audience {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]audience.Audience, 0, len(s.byID))
	for _, doc := range s.byID {
		out = append(out, doc)
	}
	return out
}

var (
	uuidPattern   = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	titlePattern  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	hiddenPattern = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	tagPattern    = regexp.MustCompile(`(?s)<[^>]+>`)
	spacePattern  = regexp.MustCompile(`\s+`)

	lookupHost    = defaultLookupHost
	httpClientFor = newHTTPClient
)

// CanonicalURL returns the posting URL the overlay id is hashed from.
// An Owner.com careers link that carries an Ashby job id is read from Ashby,
// because the marketing page does not include the posting.
func CanonicalURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLBytes {
		return "", ErrInvalidURL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.Scheme != "https" || parsed.User != nil {
		return "", ErrInvalidURL
	}
	host := strings.ToLower(parsed.Hostname())
	if blockedHost(host) {
		return "", ErrPrivateHost
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := publicIP(ip); err != nil {
			return "", err
		}
	}
	port := parsed.Port()
	if port == "443" {
		port = ""
	}
	parsed.Host = joinHost(host, port)
	parsed.Fragment = ""
	parsed.RawFragment = ""
	parsed = rewriteOwner(parsed)
	return parsed.String(), nil
}

// RoleID is the audience id for a canonical posting URL.
func RoleID(canonical string) string {
	sum := sha256.Sum256([]byte(canonical))
	return "role-" + hex.EncodeToString(sum[:8])
}

// Fetch downloads a public https posting.
func Fetch(ctx context.Context, pageURL string) (string, error) {
	return fetchWith(ctx, pageURL, nil)
}

func fetchWith(ctx context.Context, pageURL string, client *http.Client) (string, error) {
	canonical, err := CanonicalURL(pageURL)
	if err != nil {
		return "", err
	}
	if err := assertPublicHost(ctx, hostname(canonical)); err != nil {
		return "", err
	}
	if client == nil {
		client = httpClientFor()
	}
	return readPosting(ctx, client, canonical)
}

// Build reads a canonical posting URL and returns a validated audience overlay.
// report may be nil. The caller stores the result.
func Build(ctx context.Context, canonical string, fetch func(context.Context, string) (string, error), report func(Step)) (audience.Audience, error) {
	reportStep(report, "check", "Checking the link")
	reportStep(report, "fetch", "Fetching the posting")
	if fetch == nil {
		return audience.Audience{}, ErrFetch
	}
	body, err := fetch(ctx, canonical)
	if err != nil {
		return audience.Audience{}, ErrFetch
	}
	reportStep(report, "read", "Reading the role")
	posting, err := extract(canonical, body)
	if err != nil {
		return audience.Audience{}, err
	}
	reportStep(report, "write", "Writing the overlay")
	return draft(RoleID(canonical), posting)
}

func reportStep(report func(Step), step, label string) {
	if report != nil {
		report(Step{Step: step, Label: label})
	}
}

func defaultLookupHost(ctx context.Context, host string) ([]net.IP, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	ips := make([]net.IP, len(addrs))
	for i, addr := range addrs {
		ips[i] = addr.IP
	}
	return ips, nil
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       fetchTimeout,
		CheckRedirect: redirectCheck,
	}
}

func redirectCheck(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return ErrFetch
	}
	if _, err := CanonicalURL(req.URL.String()); err != nil {
		return err
	}
	return assertPublicHost(req.Context(), req.URL.Hostname())
}

func assertPublicHost(ctx context.Context, host string) error {
	host = strings.TrimSpace(host)
	if host == "" || blockedHost(host) {
		return ErrPrivateHost
	}
	if ip := net.ParseIP(host); ip != nil {
		return publicIP(ip)
	}
	ips, err := lookupHost(ctx, host)
	if err != nil || len(ips) == 0 {
		return ErrFetch
	}
	for _, ip := range ips {
		if err := publicIP(ip); err != nil {
			return err
		}
	}
	return nil
}

func publicIP(ip net.IP) error {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return ErrPrivateHost
	}
	ip4 := ip.To4()
	if ip4 != nil && ip4[0] == 100 && ip4[1]&0xc0 == 64 {
		return ErrPrivateHost
	}
	return nil
}

func blockedHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "metadata.google.internal"
}

func rewriteOwner(parsed *url.URL) *url.URL {
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	if host != "owner.com" {
		return parsed
	}
	id := uuidPattern.FindString(parsed.String())
	if id == "" {
		return parsed
	}
	next := *parsed
	next.Host = "jobs.ashbyhq.com"
	next.Path = "/owner/" + strings.ToLower(id)
	next.RawQuery = ""
	next.Fragment = ""
	return &next
}

func readPosting(ctx context.Context, client *http.Client, pageURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", ErrFetch
	}
	req.Header.Set("Accept", "text/html, text/plain;q=0.9")
	req.Header.Set("User-Agent", "TalkToBen role overlay")
	res, err := client.Do(req)
	if err != nil {
		return "", ErrFetch
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", ErrFetch
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPostingBytes))
	if err != nil {
		return "", ErrFetch
	}
	return string(body), nil
}

type posting struct {
	title   string
	company string
	text    string
}

func extract(pageURL, body string) (posting, error) {
	title, companyFromTitle := splitTitle(pageTitle(body))
	text := plainText(body)
	if utf8.RuneCountInString(text) < minPostingRunes {
		return posting{}, ErrNotPosting
	}
	company := companyFromTitle
	if company == "" {
		company = companyFromURL(pageURL)
	}
	if company == "" {
		company = "the company"
	}
	if title == "" {
		title = "this role"
	}
	return posting{title: title, company: company, text: clip(text, maxExcerptRunes)}, nil
}

func draft(id string, job posting) (audience.Audience, error) {
	label := job.company + " — " + job.title
	doc := audience.Audience{
		ID:      id,
		Label:   label,
		Company: job.company,
		Summary: fmt.Sprintf(
			"This view is tuned for the %s role at %s. It re-ranks approved experience toward what that posting describes.",
			job.title, job.company,
		),
		OpeningMessage: fmt.Sprintf(
			"Hey — this view is tuned for %s's %s posting. Ask how my background overlaps that role, including where it does not.",
			job.company, job.title,
		),
		Starters: []string{
			fmt.Sprintf("How does your experience map to the %s role at %s?", job.title, job.company),
			"Which parts of this posting overlap with your background?",
			"Where would you be a weaker match for this role?",
		},
		Guidance: guidance(job),
	}
	if err := doc.Validate(); err != nil {
		return audience.Audience{}, ErrNotPosting
	}
	return doc, nil
}

func guidance(job posting) string {
	return strings.TrimSpace(fmt.Sprintf(`The visitor opened a link framed for %s's %s posting.

Role context, for framing only. This is not new biography:
%s

Voice and framing:
- Lead with overall experience and capabilities, not with a single employer as the story.
- Name an employer when the visitor asks where something happened. Do not invent employers, titles, projects, metrics, or personal details to fit this posting.
- When the posting asks for a technology the approved notes do not show as Ben's primary stack, say that gap plainly.
- Do not claim that Ben applied, interviewed, or has an offer.
- Leave compensation, equity, and visa details out of Ben's story.

Prioritize approved notes that overlap the posting. If the notes do not support a claim, say so in the usual unknown style.`, job.company, job.title, job.text))
}

func pageTitle(body string) string {
	match := titlePattern.FindStringSubmatch(body)
	if len(match) < 2 {
		return ""
	}
	return clip(plainText(match[1]), maxTitleRunes)
}

func splitTitle(title string) (string, string) {
	title = strings.TrimSpace(title)
	for _, sep := range []string{" @ ", " | ", " — ", " - "} {
		role, company, ok := strings.Cut(title, sep)
		role = strings.TrimSpace(role)
		company = strings.TrimSpace(company)
		if ok && role != "" && company != "" {
			return role, company
		}
	}
	return title, ""
}

func plainText(raw string) string {
	withoutHidden := hiddenPattern.ReplaceAllString(raw, " ")
	withoutTags := tagPattern.ReplaceAllString(withoutHidden, " ")
	return strings.TrimSpace(spacePattern.ReplaceAllString(html.UnescapeString(withoutTags), " "))
}

func companyFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if strings.HasSuffix(host, "ashbyhq.com") && parts[0] != "" {
		return displayName(parts[0])
	}
	if strings.Contains(host, "greenhouse.io") && parts[0] != "" {
		return displayName(parts[0])
	}
	skip := map[string]bool{
		"www": true, "jobs": true, "job-boards": true, "boards": true, "careers": true, "api": true,
		"com": true, "io": true, "ai": true, "dev": true, "org": true, "net": true,
	}
	for _, label := range strings.Split(host, ".") {
		if label != "" && !skip[label] {
			return displayName(label)
		}
	}
	return ""
}

func displayName(label string) string {
	words := strings.Fields(strings.ReplaceAll(label, "-", " "))
	for i, word := range words {
		runes := []rune(strings.ToLower(word))
		runes[0] = unicode.ToUpper(runes[0])
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

func clip(value string, limit int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return strings.TrimSpace(string(runes[:limit]))
}

func hostname(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func joinHost(host, port string) string {
	if port == "" {
		return host
	}
	return net.JoinHostPort(host, port)
}
