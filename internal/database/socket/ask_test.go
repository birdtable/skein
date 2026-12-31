package socket_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/database/socket"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A message that writes is refused before any database is opened for it.
//
// What it costs when this fails: anyone who reaches the socket changes rows.
func TestAWriteOpensNoDatabase(t *testing.T) {
	t.Parallel()
	asks := socket.Asks(func(http.ResponseWriter, *http.Request, string) (any, bool) {
		t.Error("a database was opened")
		return nil, false
	})
	for _, name := range spec.DatabaseWrites() {
		b, err := json.Marshal(spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		asks.ServeHTTP(w, httptest.NewRequest(http.MethodPost, spec.DatabaseAskPath+"machine", strings.NewReader(string(b))))
		var a spec.DatabaseAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || a.Refused == nil {
			t.Errorf("%s came to %s, %v, want it refused", name, w.Body, err)
		}
	}
}
