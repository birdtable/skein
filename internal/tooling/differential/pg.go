//go:build differential

package differential

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
)

// Version is the PostgreSQL the differential test runs, the one
// scripts/pg-cache pins.
const Version = embeddedpostgres.V18

// CacheDir is the clone's cache that scripts/pg-cache fills, under root,
// the clone's top folder: .tools is ignored by git.
func CacheDir(root string) string { return filepath.Join(root, ".tools", "pg-cache") }

// ErrNoCache is Start's refusal when the cache holds no archive for this
// machine: scripts/pg-cache fills it, and nothing else fetches.
var ErrNoCache = errors.New("no PostgreSQL archive in the cache: run scripts/pg-cache")

// noRepository is where embedded-postgres would fetch an archive the cache
// lacks: a loopback port nothing listens on, so a run never reaches the
// network even if the cache check above it were wrong.
const noRepository = "http://127.0.0.1:1"

// A Server is a running PostgreSQL.
type Server struct {
	pg  *embeddedpostgres.EmbeddedPostgres
	URL string // its connection string, on 127.0.0.1
	log *bytes.Buffer
}

// Archive is the PostgreSQL archive in cache, named as embedded-postgres
// names it: embedded-postgres-binaries-<system>-<arch>-<Version>.txz.
// scripts/pg-cache puts this machine's one there, and embedded-postgres
// itself picks the system and the architecture it reads, so this file names
// no system (arch.ports.24). No archive is ErrNoCache, naming
// scripts/pg-cache; more than one is refused, naming them, as the cache is
// the clone's and holds its machine's alone.
func Archive(cache string) (string, error) {
	found, err := filepath.Glob(filepath.Join(cache, "embedded-postgres-binaries-*-"+string(Version)+".txz"))
	if err != nil {
		return "", err
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no PostgreSQL %s in %s: %w", Version, cache, ErrNoCache)
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("%d archives of PostgreSQL %s in %s, where scripts/pg-cache puts one: %v", len(found), Version, cache, found)
}

// Start starts PostgreSQL from the archive in cache, with its binaries and
// data under dir, listening on 127.0.0.1 alone, on a port of the dynamic
// range that embedded-postgres finds free as it starts: a taken one is tried
// again with another, portTries in all. It refuses with ErrNoCache, naming
// scripts/pg-cache, when the archive is not there.
func Start(cache, dir string) (*Server, error) {
	archive, err := Archive(cache)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(archive); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not an archive: %w", archive, ErrNoCache)
	}
	var cfg embeddedpostgres.Config
	var pg *embeddedpostgres.EmbeddedPostgres
	log := &bytes.Buffer{}
	for try := 1; ; try++ {
		port, err := randomPort()
		if err != nil {
			return nil, err
		}
		log.Reset()
		cfg = embeddedpostgres.DefaultConfig().
			Version(Version).
			Port(port).
			CachePath(cache).
			RuntimePath(filepath.Join(dir, "runtime")).
			DataPath(filepath.Join(dir, "data")).
			BinaryRepositoryURL(noRepository).
			StartParameters(map[string]string{"listen_addresses": "127.0.0.1"}).
			Logger(log)
		pg = embeddedpostgres.NewDatabase(cfg)
		err = pg.Start()
		if err == nil {
			break
		}
		if !portTaken(err) || try == portTries {
			return nil, fmt.Errorf("PostgreSQL %s did not start: %w\n%s", Version, err, log)
		}
	}
	return &Server{pg: pg, URL: cfg.GetConnectionURL() + "?sslmode=disable", log: log}, nil
}

// Stop stops the server and says what it logged when it could not.
func (s *Server) Stop() error {
	if err := s.pg.Stop(); err != nil {
		return fmt.Errorf("PostgreSQL did not stop: %w\n%s", err, s.log)
	}
	return nil
}

// Log is what the server has logged.
func (s *Server) Log() io.Reader { return bytes.NewReader(s.log.Bytes()) }

// portTries is how many ports Start tries before it gives up: each is
// taken with odds of a few in sixteen thousand on a busy machine.
const portTries = 8

// randomPort is a port of the dynamic range, 49152 to 65535, at random.
// skein binds nothing to find a free one: embedded-postgres checks the port
// as it starts, and Start tries another when it is taken.
func randomPort() (uint32, error) {
	const first, size = 49152, 65536 - 49152
	n, err := rand.Int(rand.Reader, big.NewInt(size))
	if err != nil {
		return 0, err
	}
	return uint32(first + n.Int64()), nil //nolint:gosec // below 65536
}

// portTaken is whether err is embedded-postgres's refusal of a port another
// process listens on, which it says only in words.
func portTaken(err error) bool {
	return strings.HasPrefix(err.Error(), "process already listening on port ")
}
