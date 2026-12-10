package roleoverlay

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const ownerCareers = "https://www.owner.com/careers/role?=0b373b8f-ca11-4a4a-ad68-76ffd79a35d6"
const ownerAshby = "https://jobs.ashbyhq.com/owner/0b373b8f-ca11-4a4a-ad68-76ffd79a35d6"
const ownerRoleID = "role-0e3663d616e3abbc"

func TestCanonicalURL(t *testing.T) {
	got, err := CanonicalURL(ownerCareers)
	if err != nil {
		t.Fatal(err)
	}
	if got != ownerAshby {
		t.Fatalf("canonical = %q", got)
	}
	if RoleID(got) != ownerRoleID {
		t.Fatalf("id = %q", RoleID(got))
	}

	withPort, err := CanonicalURL("https://EXAMPLE.com:443/jobs/1#top")
	if err != nil || withPort != "https://example.com/jobs/1" {
		t.Fatalf("port strip = %q %v", withPort, err)
	}
	kept, err := CanonicalURL("https://example.com:8443/jobs/1")
	if err != nil || kept != "https://example.com:8443/jobs/1" {
		t.Fatalf("custom port = %q %v", kept, err)
	}
	publicLiteral, err := CanonicalURL("https://8.8.8.8/jobs")
	if err != nil || publicLiteral != "https://8.8.8.8/jobs" {
		t.Fatalf("public literal = %q %v", publicLiteral, err)
	}
	plainOwner, err := CanonicalURL("https://owner.com/careers")
	if err != nil || plainOwner != "https://owner.com/careers" {
		t.Fatalf("owner without id = %q %v", plainOwner, err)
	}

	for _, raw := range []string{
		"",
		"   ",
		"http://example.com/jobs",
		"https://user:pass@example.com/jobs",
		"https://",
		strings.Repeat("https://example.com/", 200),
		"https://localhost/jobs",
		"https://api.localhost/jobs",
		"https://metadata.google.internal/latest",
		"https://127.0.0.1/jobs",
		"https://10.1.2.3/jobs",
		"https://169.254.169.254/latest",
		"https://0.0.0.0/jobs",
		"https://224.0.0.1/jobs",
		"https://100.64.1.1/jobs",
		"https://[::1]/jobs",
	} {
		if _, err := CanonicalURL(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	if _, err := CanonicalURL("https://127.0.0.1/jobs"); !errors.Is(err, ErrPrivateHost) {
		t.Fatalf("private = %v", err)
	}
	if _, err := CanonicalURL("notaurl"); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("invalid = %v", err)
	}
}

func TestPublicIPNil(t *testing.T) {
	if err := publicIP(nil); !errors.Is(err, ErrPrivateHost) {
		t.Fatal(err)
	}
}

func TestAssertPublicHost(t *testing.T) {
	orig := lookupHost
	t.Cleanup(func() { lookupHost = orig })

	if err := assertPublicHost(context.Background(), " "); !errors.Is(err, ErrPrivateHost) {
		t.Fatal(err)
	}
	if err := assertPublicHost(context.Background(), "8.8.8.8"); err != nil {
		t.Fatal(err)
	}
	lookupHost = func(context.Context, string) ([]net.IP, error) {
		return nil, errors.New("dns")
	}
	if err := assertPublicHost(context.Background(), "example.com"); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	lookupHost = func(context.Context, string) ([]net.IP, error) {
		return nil, nil
	}
	if err := assertPublicHost(context.Background(), "example.com"); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	lookupHost = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("1.1.1.1"), net.ParseIP("10.0.0.1")}, nil
	}
	if err := assertPublicHost(context.Background(), "example.com"); !errors.Is(err, ErrPrivateHost) {
		t.Fatal(err)
	}
	lookupHost = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("1.1.1.1")}, nil
	}
	if err := assertPublicHost(context.Background(), "example.com"); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultLookupHost(t *testing.T) {
	ips, err := defaultLookupHost(context.Background(), "localhost")
	if err != nil || len(ips) == 0 {
		t.Fatal(err, ips)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := defaultLookupHost(ctx, "no-such-host.invalid"); err == nil {
		t.Fatal("expected lookup error")
	}
}

func TestRedirectCheck(t *testing.T) {
	orig := lookupHost
	t.Cleanup(func() { lookupHost = orig })
	lookupHost = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("1.1.1.1")}, nil
	}
	via := []*http.Request{httptest.NewRequest(http.MethodGet, "https://example.com/a", nil)}
	tooMany := []*http.Request{via[0], via[0], via[0]}
	if err := redirectCheck(httptest.NewRequest(http.MethodGet, "https://example.com/b", nil), tooMany); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if err := redirectCheck(httptest.NewRequest(http.MethodGet, "https://127.0.0.1/x", nil), via); !errors.Is(err, ErrPrivateHost) {
		t.Fatal(err)
	}
	if err := redirectCheck(httptest.NewRequest(http.MethodGet, "https://example.com/b", nil), via); err != nil {
		t.Fatal(err)
	}
}

func TestFetchAndRead(t *testing.T) {
	origLookup := lookupHost
	origClient := httpClientFor
	t.Cleanup(func() {
		lookupHost = origLookup
		httpClientFor = origClient
	})
	lookupHost = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("1.1.1.1")}, nil
	}
	page := "<title>Senior Backend Engineer @ Example</title><p>" + strings.Repeat("systems ", 20) + "</p>"
	httpClientFor = func() *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return textResponse(http.StatusOK, page), nil
		})}
	}
	body, err := Fetch(context.Background(), "https://example.com/jobs/1")
	if err != nil || !strings.Contains(body, "Senior Backend Engineer") {
		t.Fatal(err, body)
	}

	httpClientFor = func() *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return textResponse(http.StatusNotFound, "missing"), nil
		})}
	}
	if _, err := Fetch(context.Background(), "https://example.com/jobs/1"); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	httpClientFor = func() *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial")
		})}
	}
	if _, err := Fetch(context.Background(), "https://example.com/jobs/1"); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	httpClientFor = func() *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(errReader{}), Header: make(http.Header)}, nil
		})}
	}
	if _, err := Fetch(context.Background(), "https://example.com/jobs/1"); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fetchWith(ctx, "https://example.com/jobs/1", httpClientFor()); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if _, err := readPosting(context.Background(), http.DefaultClient, "://bad"); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if _, err := Fetch(context.Background(), "https://10.0.0.1/jobs"); !errors.Is(err, ErrPrivateHost) {
		t.Fatal(err)
	}
	lookupHost = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.1")}, nil
	}
	if _, err := Fetch(context.Background(), "https://example.com/jobs/1"); !errors.Is(err, ErrPrivateHost) {
		t.Fatal(err)
	}
}

func TestBuildDraftAndStore(t *testing.T) {
	page := "<style>body{}</style><script>var x</script><title>Senior Backend Engineer @ Example.com</title><p>" +
		strings.Repeat("distributed systems ", 30) + "</p>"
	var steps []string
	doc, err := Build(context.Background(), ownerAshby, func(context.Context, string) (string, error) {
		return page, nil
	}, func(step Step) { steps = append(steps, step.Step) })
	if err != nil {
		t.Fatal(err)
	}
	if doc.ID != ownerRoleID || doc.Company != "Example.com" {
		t.Fatalf("doc = %+v", doc)
	}
	if strings.Join(steps, ",") != "check,fetch,read,write" {
		t.Fatalf("steps = %v", steps)
	}
	if _, err := Build(context.Background(), ownerAshby, nil, nil); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), ownerAshby, func(context.Context, string) (string, error) {
		return "", errors.New("down")
	}, nil); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), "https://com/jobs", func(context.Context, string) (string, error) {
		return "<p>short</p>", nil
	}, nil); !errors.Is(err, ErrNotPosting) {
		t.Fatal(err)
	}
	fallback, err := Build(context.Background(), "https://com/jobs", func(context.Context, string) (string, error) {
		return "<div>" + strings.Repeat("platform ", 20) + "</div>", nil
	}, nil)
	if err != nil || fallback.Company != "the company" || !strings.Contains(fallback.Label, "this role") {
		t.Fatal(err, fallback)
	}
	ashby, err := extract("https://jobs.ashbyhq.com/owner/abc", "<title>Engineer</title><p>"+strings.Repeat("api ", 20)+"</p>")
	if err != nil || ashby.company != "Owner" {
		t.Fatal(err, ashby)
	}
	board, err := extract("https://job-boards.greenhouse.io/seesaw/jobs/1", "<p>"+strings.Repeat("api ", 20)+"</p>")
	if err != nil || board.company != "Seesaw" || board.title != "this role" {
		t.Fatal(err, board)
	}
	if companyFromURL("%") != "" || companyFromURL("https://jobs.ashbyhq.com") != "Ashbyhq" {
		t.Fatal(companyFromURL("https://jobs.ashbyhq.com"))
	}
	if companyFromURL("https://boards.greenhouse.io") != "Greenhouse" {
		t.Fatal(companyFromURL("https://boards.greenhouse.io"))
	}
	if _, err := draft("NOT-AN-ID", posting{title: "Role", company: "Co", text: "notes"}); !errors.Is(err, ErrNotPosting) {
		t.Fatal(err)
	}
	long := clip(strings.Repeat("a", maxTitleRunes+5), maxTitleRunes)
	if len([]rune(long)) != maxTitleRunes {
		t.Fatalf("clip = %d", len([]rune(long)))
	}
	role, company := splitTitle(" @ Missing role")
	if company != "" || role != "@ Missing role" {
		t.Fatalf("split = %q %q", role, company)
	}
	if hostname("%") != "" {
		t.Fatal(hostname("%"))
	}

	var empty *Store
	empty.Put(doc)
	if _, ok := empty.Lookup(doc.ID); ok || empty.List() != nil {
		t.Fatal("nil store")
	}
	store := NewStore()
	if _, ok := store.Lookup("missing"); ok {
		t.Fatal("missing")
	}
	store.Put(doc)
	store.Put(doc)
	got, ok := store.Lookup("  " + doc.ID + " ")
	if !ok || got.ID != doc.ID || len(store.List()) != 1 {
		t.Fatal(ok, got, store.List())
	}
}

func TestHTTPClientTimeout(t *testing.T) {
	client := newHTTPClient()
	if client.Timeout != fetchTimeout || client.CheckRedirect == nil {
		t.Fatalf("client = %+v", client)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (r roundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return r(req)
}

func textResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read") }
func (errReader) Close() error             { return nil }
