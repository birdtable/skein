package machine

import "os"

// ReadWSLConf reads the file at path, WSL's /etc/wsl.conf: doctor's one read
// of it, handed to the finding that needs its text. A file that is not there
// is an error that satisfies fs.ErrNotExist.
func ReadWSLConf(path string) ([]byte, error) {
	return os.ReadFile(path) //nolint:gosec // the path is WSL's own config file
}
