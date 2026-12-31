package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-socket/dial"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ownAcme asks the engine at addr to own the fleet acme, its roster file,
// and gives the answer's status.
func ownAcme(t *testing.T, addr, file string) int {
	t.Helper()
	dialAt := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dialAt}, Timeout: 10 * time.Second}
	body := fmt.Sprintf(`{"contract":%d,"name":%q,"file":%q}`, spec.DoorVersion, "acme", file)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://engine"+door.OwnPath, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var v json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatalf("own acme: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Logf("own acme: %s", v)
	}
	return resp.StatusCode
}
