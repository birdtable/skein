// Package web is the view's page: the Astro site in site/, built into site/dist and carried
// in dist/, which the binary embeds and serves. task build and a release hand it to go build
// through -overlay and write nothing in dist/ (B-719); task embed copies it there for a plain
// go build. A fresh clone holds only dist/placeholder.txt, so go build works without
// Node, and a binary built that way serves no page and says so. The page reads the contract
// in internal/app/query/shape and nothing else.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// all: because the page's scripts are under _astro/, and go:embed leaves out a name
// beginning with _ or . unless told to take everything.
//
//go:embed all:dist
var embedded embed.FS

// placeholder is the one file a build without the page holds.
const placeholder = "placeholder.txt"

// CSP is the page's Content-Security-Policy: everything from the server itself and
// nothing inline, so a message that got past the escaping still runs nothing and loads
// nothing from anywhere else. No style is inline either: the page
// sets its few computed styles through the CSSOM. frame-ancestors is 'self' so the
// browser checks can hold the page in a frame of the same origin.
const CSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; " +
	"connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'; object-src 'none'"

// The marks the built pages carry, filled per page so every URL stays relative and the
// page holds under any prefix tailscale serve puts in front of it (site/scripts/relative.mjs).
const (
	rootMark    = "{{root}}"
	projectMark = "{{project}}"
)

// Carried is the page this binary carries.
func Carried() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // dist is embedded by the line above, so it is there
	}
	return sub
}

// HasPage is whether fsys is a page: it has both pages. A build that holds only the
// placeholder is not.
func HasPage(fsys fs.FS) bool {
	for _, p := range []string{"index.html", "project.html"} {
		if fi, err := fs.Stat(fsys, p); err != nil || !fi.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// Handler serves fsys: the home at /, a project at /p/<project>/, and the page's files
// beside them. The security headers, CSP's among them, are the view's guard's
// (internal/view, github.com/unrolled/secure), which every answer passes through.
func Handler(fsys fs.FS) http.Handler {
	mux := http.NewServeMux()
	if !HasPage(fsys) {
		mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("this skein was built without its page: make page, then build it again\n"))
		})
		return mux
	}
	tags := etags(fsys)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		page(w, fsys, "index.html", "./", "")
	})
	mux.HandleFunc("GET /p/{project}/{$}", func(w http.ResponseWriter, r *http.Request) {
		page(w, fsys, "project.html", "../../", r.PathValue("project"))
	})
	// The mux's own redirect for a missing slash is absolute, which drops the prefix
	// tailscale serve adds; this one is relative to the request.
	mux.HandleFunc("GET /p/{project}", func(w http.ResponseWriter, r *http.Request) {
		to := path.Base(r.URL.Path) + "/"
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusMovedPermanently)
	})
	// The agent route: the project's page, told the agent. The page does not
	// focus it, so the agent rides on the query, relatively.
	mux.HandleFunc("GET /p/{project}/agents/{agent}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "../?agent="+url.QueryEscape(r.PathValue("agent")))
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("GET /{file...}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("file")
		if name == placeholder || strings.HasSuffix(name, ".html") {
			http.NotFound(w, r)
			return
		}
		asset(w, r, fsys, name, tags[name])
	})
	return mux
}

func page(w http.ResponseWriter, fsys fs.FS, name, root, project string) {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		http.Error(w, "the page is not here", http.StatusNotFound)
		return
	}
	b = bytes.ReplaceAll(b, []byte(rootMark), []byte(root))
	b = bytes.ReplaceAll(b, []byte(projectMark), []byte(html.EscapeString(project)))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

// pinned is the type a file named with ext is served as where the OS's table can say
// otherwise: a module needs its JavaScript type. ok is false for every other ext.
func pinned(ext string) (ct string, ok bool) {
	switch ext {
	case ".js":
		return "text/javascript; charset=utf-8", true
	case ".woff2":
		return "font/woff2", true
	case ".woff":
		return "font/woff", true
	}
	return "", false
}

// asset is one of the page's files, answered by net/http's ServeContent: the ETag's
// If-None-Match, ranges and HEAD are its, and a type not pinned comes from the name or the
// content. One whose name carries its content's hash, as all under _astro/ do, is kept for
// a year; the rest are asked again each visit.
func asset(w http.ResponseWriter, r *http.Request, fsys fs.FS, name, tag string) {
	f, err := fsys.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close() //nolint:errcheck // read only: a failed close changes nothing served
	fi, err := f.Stat()
	rs, seeks := f.(io.ReadSeeker)
	if err != nil || fi.IsDir() || !seeks {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	if ct, ok := pinned(path.Ext(name)); ok {
		h.Set("Content-Type", ct)
	}
	if strings.HasPrefix(name, "_astro/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if tag != "" {
		h.Set("ETag", tag)
	}
	http.ServeContent(w, r, name, time.Time{}, rs)
}

// etags is a content hash per file, so a browser reads a file again only when the binary
// serving it changed.
func etags(fsys fs.FS) map[string]string {
	out := map[string]string{}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[p] = `"` + hex.EncodeToString(sum[:8]) + `"`
		return nil
	})
	return out
}
