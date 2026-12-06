package otlp

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestPostSendsTheSpansGzipped holds the wire: a POST to /v1/traces under the endpoint, gzipped
// JSON, the person's header as given, and the body the same bytes Spans made.
//
// What it costs when this fails: a collector reads an empty or garbled body and drops the run
// without a word, or a token configured in machine.toml never reaches it.
func TestPostSendsTheSpansGzipped(t *testing.T) {
	t.Parallel()
	r, calls, tools := fixture()
	want, _ := Spans(r, calls, tools)
	var gotPath, gotAuth, gotType, gotEnc string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotPath, gotAuth = req.URL.Path, req.Header.Get("Authorization")
		gotType, gotEnc = req.Header.Get("Content-Type"), req.Header.Get("Content-Encoding")
		zr, err := gzip.NewReader(req.Body)
		if err == nil {
			gotBody, _ = io.ReadAll(zr)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	s := Sink{Endpoint: srv.URL + "/", Headers: map[string]string{"Authorization": "Bearer from-machine-toml"}}
	if err := s.Post(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/traces" || gotType != "application/json" || gotEnc != "gzip" || gotAuth != "Bearer from-machine-toml" {
		t.Errorf("path %q type %q encoding %q auth %q", gotPath, gotType, gotEnc, gotAuth)
	}
	if string(gotBody) != string(want) {
		t.Errorf("the collector read %d bytes, want the %d Spans made", len(gotBody), len(want))
	}
}

// TestPostFailureNamesTheStatusOnly holds that a refusal says its status and never the reply's
// body, which a collector may fill with the header it was sent.
func TestPostFailureNamesTheStatusOnly(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad token Bearer from-machine-toml", http.StatusUnauthorized)
	}))
	defer srv.Close()
	err := Sink{Endpoint: srv.URL}.Post(context.Background(), []byte("{}"))
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("a 401 gave %v, want an error naming it", err)
	}
	if strings.Contains(err.Error(), "from-machine-toml") {
		t.Errorf("the error carries the reply: %v", err)
	}
}
