package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// built is a page as site/scripts/relative.mjs leaves it: every URL behind {{root}}.
var built = fstest.MapFS{
	"index.html":           {Data: []byte(`<meta name="skein-root" content="{{root}}"><meta name="skein-project" content="{{project}}"><title>skein view</title><script type="module" src="{{root}}_astro/main.1a2b.js"></script>`)},
	"project.html":         {Data: []byte(`<meta name="skein-root" content="{{root}}"><meta name="skein-project" content="{{project}}"><title>skein view</title>`)},
	"_astro/main.1a2b.js":  {Data: []byte(`import"./x.js"`)},
	"_astro/f.woff2":       {Data: []byte("wOF2")},
	"skein.svg":            {Data: []byte("<svg/>")},
	"favicon-16.png":       {Data: []byte("\x89PNG")},
	"apple-touch-icon.png": {Data: []byte("\x89PNG")},
	placeholder:            {Data: []byte("x")},
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	return rec
}

// The page works under any prefix: / is told its root is ./, a project page ../../, and a
// project with no slash is sent on relatively, never to an absolute path a prefix would lose,
// and so is the agent route, to its project's page.
//
// What it costs when this fails: behind tailscale serve --set-path the page loads nothing.
func TestThePageIsToldWhereItsRootIsRelatively(t *testing.T) {
	h := Handler(built)
	home := get(t, h, "/")
	if home.Code != http.StatusOK || !strings.Contains(home.Body.String(), `content="./"`) || !strings.Contains(home.Body.String(), `src="./_astro/main.1a2b.js"`) {
		t.Errorf("/: %d %s", home.Code, home.Body)
	}
	p := get(t, h, "/p/acme/")
	if p.Code != http.StatusOK || !strings.Contains(p.Body.String(), `name="skein-root" content="../../"`) || !strings.Contains(p.Body.String(), `content="acme"`) {
		t.Errorf("/p/acme/: %d %s", p.Code, p.Body)
	}
	r := get(t, h, "/p/acme?demo=1")
	if r.Code != http.StatusMovedPermanently || r.Header().Get("Location") != "acme/?demo=1" {
		t.Errorf("/p/acme: %d %q", r.Code, r.Header().Get("Location"))
	}
	a := get(t, h, "/p/acme/agents/builder%202")
	if a.Code != http.StatusFound || a.Header().Get("Location") != "../?agent=builder+2" {
		t.Errorf("/p/acme/agents/builder 2: %d %q", a.Code, a.Header().Get("Location"))
	}
	if strings.Contains(home.Body.String()+p.Body.String(), "{{") {
		t.Error("a mark is left in a page")
	}
}

// A project's name reaches the page escaped: a request can name anything.
func TestAProjectNameIsEscapedIntoThePage(t *testing.T) {
	rec := get(t, Handler(built), `/p/%22%3E%3Cscript%3Ealert(1)%3C%2Fscript%3E/`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "<script>alert") || !strings.Contains(rec.Body.String(), "&#34;&gt;&lt;script&gt;") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// The policy is self only, nothing inline; the view's guard sets it on every answer
// (internal/view's TestEveryAnswerCarriesTheHeaders).
func TestThePolicyIsStrict(t *testing.T) {
	for _, refuse := range []string{"unsafe-inline", "unsafe-eval", "http:", "https:", "*", "data:"} {
		if strings.Contains(CSP, refuse) {
			t.Errorf("the policy allows %s", refuse)
		}
	}
	if !strings.Contains(CSP, "script-src 'self'") || !strings.Contains(CSP, "style-src 'self'") || !strings.Contains(CSP, "default-src 'none'") {
		t.Errorf("the policy is not self only: %s", CSP)
	}
}

// The files: a module as JavaScript, a hashed file kept a year, a page never served by its
// file name, and the placeholder never at all.
func TestThePagesFilesAreServedAsWhatTheyAre(t *testing.T) {
	h := Handler(built)
	js := get(t, h, "/_astro/main.1a2b.js")
	if js.Code != http.StatusOK || !strings.HasPrefix(js.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(js.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("js: %d %v", js.Code, js.Header())
	}
	if f := get(t, h, "/_astro/f.woff2"); f.Header().Get("Content-Type") != "font/woff2" {
		t.Errorf("font: %q", f.Header().Get("Content-Type"))
	}
	if s := get(t, h, "/skein.svg"); s.Code != http.StatusOK || s.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("svg: %d %v", s.Code, s.Header())
	}
	for _, path := range []string{"/favicon-16.png", "/apple-touch-icon.png"} {
		if p := get(t, h, path); p.Code != http.StatusOK || p.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s: %d %v", path, p.Code, p.Header())
		}
	}
	for _, path := range []string{"/index.html", "/project.html", "/" + placeholder, "/nothing-here", "/_astro", "/_astro/"} {
		if rec := get(t, h, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	tag := js.Header().Get("ETag")
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/_astro/main.1a2b.js", nil)
	req.Header.Set("If-None-Match", tag)
	Handler(built).ServeHTTP(rec, req)
	if tag == "" || rec.Code != http.StatusNotModified {
		t.Errorf("etag %q: %d", tag, rec.Code)
	}
	// net/http's conditional rules, not a string compare: a list naming the tag is a match,
	// and HEAD answers the headers without the file.
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/_astro/main.1a2b.js", nil)
	req.Header.Set("If-None-Match", `"other", `+tag)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Errorf("a list naming the etag: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodHead, "/_astro/main.1a2b.js", nil))
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("ETag") != tag || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Errorf("head: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

// A binary built without the page says so, and a tree with only the placeholder is no page.
//
// What it costs when this fails: a fresh clone does not build, or a build without the page
// serves a blank one.
func TestABuildWithoutThePageSaysSo(t *testing.T) {
	if _, err := fs.Stat(embedded, "dist/"+placeholder); err != nil {
		t.Fatalf("the placeholder is not embedded: %v", err)
	}
	none := fstest.MapFS{placeholder: {Data: []byte("x")}}
	if HasPage(none) {
		t.Error("the placeholder alone was taken for a page")
	}
	rec := get(t, Handler(none), "/")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "make page") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if !HasPage(built) {
		t.Error("a page was not taken for one")
	}
}

var absolute = regexp.MustCompile(`\b(?:src|href)="(?:/[^/]|https?:)|url\(\s*['"]?(?:/|https?:)`)

// The page the binary carries, when it carries one: no URL in it is absolute, no script or
// style is inline, and it holds no inline handler.
func TestTheCarriedPageHoldsNoAbsoluteURLAndNothingInline(t *testing.T) {
	page := Carried()
	if !HasPage(page) {
		t.Skip("this build carries no page (make page); the fixture tests above hold the serving")
	}
	n := 0
	_ = fs.WalkDir(page, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") && !strings.HasSuffix(p, ".css") {
			return err
		}
		b, _ := fs.ReadFile(page, p)
		s := string(b)
		n++
		if m := absolute.FindString(s); m != "" {
			t.Errorf("%s holds an absolute URL: %s", p, m)
		}
		if strings.HasSuffix(p, ".html") {
			if regexp.MustCompile(`<script(?:\s+type="module")?>`).MatchString(s) || strings.Contains(s, "<style") || regexp.MustCompile(`\son[a-z]+=`).MatchString(s) || strings.Contains(s, ` style="`) {
				t.Errorf("%s holds an inline script, style or handler", p)
			}
		}
		return nil
	})
	if n < 3 {
		t.Errorf("only %d pages and stylesheets were read", n)
	}
}

// The absolute-URL check above, against the forms it is for.
func TestTheAbsoluteURLCheckFindsWhatItLooksFor(t *testing.T) {
	for _, bad := range []string{`src="/_astro/a.js"`, `href="https://cdn.example.com/x.css"`, `url(/_astro/f.woff2)`, `url("http://x")`} {
		if !absolute.MatchString(bad) {
			t.Errorf("missed %s", bad)
		}
	}
	for _, ok := range []string{`src="./_astro/a.js"`, `href="../../skein.svg"`, `url(./f.woff2)`, `href="#hatch"`} {
		if absolute.MatchString(ok) {
			t.Errorf("flagged %s", ok)
		}
	}
}
