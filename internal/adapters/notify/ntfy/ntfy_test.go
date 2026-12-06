package ntfy_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/notify"
	"github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/adapters/notify/ntfy"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ntfy gets one POST to the topic: the body is the line, the headers the
// title, priority and tags (docs.ntfy.sh/publish), and no buttons, which
// ntfy does not show. The server is the test's own, on loopback: no
// notification leaves the machine.
func TestNtfyPostsOneMessage(t *testing.T) {
	var got *http.Request
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	n := ntfy.Ntfy{URL: srv.URL + "/skein"}
	d, err := n.Send(context.Background(), spec.Route{}, spec.Note{Title: "acme: builder-2\nstalled", Body: "builder-2 stalled for 22m", Priority: 9, Tags: []string{"skein", "stalled"}},
		[]spec.Button{{Label: "park", Command: "skein park builder-2 --apply"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/skein" || body != "builder-2 stalled for 22m" ||
		got.Header.Get("Title") != "acme: builder-2 stalled" || got.Header.Get("Priority") != "5" || got.Header.Get("Tags") != "skein,stalled" {
		t.Errorf("%s %s %q %v", got.Method, got.URL, body, got.Header)
	}
	if got.Header.Get("Actions") != "" || d.Route != (spec.Route{Kind: "topic", Addr: srv.URL + "/skein"}) {
		t.Errorf("buttons were sent, or the delivery names another route: %v %+v", got.Header, d)
	}
	if _, err := (ntfy.Ntfy{URL: srv.URL + "/broken"}).Send(context.Background(), spec.Route{}, spec.Note{}, nil); err == nil {
		t.Error("a 502 was read as sent")
	}
	if _, err := (ntfy.Ntfy{URL: "http://127.0.0.1:1/x"}).Send(context.Background(), spec.Route{}, spec.Note{}, nil); err == nil {
		t.Error("a refused connection was read as sent")
	}
	if _, err := (ntfy.Ntfy{URL: "://"}).Send(context.Background(), spec.Route{}, spec.Note{}, nil); err == nil {
		t.Error("a broken URL")
	}
	if _, err := (ntfy.Ntfy{}).Send(context.Background(), spec.Route{}, spec.Note{}, nil); !errors.Is(err, spec.ErrNoRoute) {
		t.Errorf("no URL at all: %v, want ErrNoRoute", err)
	}
	if n.Name() != "ntfy" || (&fake.Fake{}).Name() != "fake" || len(n.Routes()) != 1 || n.Routes()[0].Addr != srv.URL+"/skein" {
		t.Error("names or routes")
	}
}

// machine.toml chooses the channel: ntfy when [notify] names a topic URL,
// and for none no Notifier at all, the empty channel being no adapter
// (ruling 84). Both adapters are spec.Notifiers.
func TestTheChannelIsMachineTomls(t *testing.T) {
	if n := notify.FromMachine(""); n != nil {
		t.Errorf("no [notify] is a Notifier: %#v", n)
	}
	if n, ok := notify.FromMachine("https://box.example.com/skein").(ntfy.Ntfy); !ok || n.URL != "https://box.example.com/skein" {
		t.Error("ntfy")
	}
	var c spec.Channels
	if c.Notifier("https://box.example.com/skein") != nil || c.Warning("") != "" {
		t.Error("a registry nothing filled named a channel or a warning")
	}
	notify.Register(&c)
	if c.Notifier("") != nil || c.Notifier("https://box.example.com/skein") == nil {
		t.Error("the registry filled does not name what FromMachine does")
	}
	var _ spec.Notifier = ntfy.Ntfy{}
	var _ spec.Notifier = &fake.Fake{}
}

// #339: the warning is the adapter's: said for a machine.toml with no [notify]
// ntfy, naming the setting, and empty once one is set.
//
// What it costs when this fails: the core names the vendor again to say it,
// or an operator with a channel is told to set one.
func TestOnlyAMachineWithNoChannelIsToldSo(t *testing.T) {
	if w := notify.Missing(""); !strings.Contains(w, "[notify] ntfy") {
		t.Errorf("no channel: %q", w)
	}
	if w := notify.Missing("https://box.example.com/skein"); w != "" {
		t.Errorf("a channel set: %q", w)
	}
}
