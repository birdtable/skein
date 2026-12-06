package oskeychain

import "sync"

// Fake is a Store in memory, for tests: it holds what it is given and
// touches no keychain, file or program. The zero Fake is ready.
type Fake struct {
	mu   sync.Mutex
	vals map[[2]string]string
}

// Set stores value under service and name.
func (f *Fake) Set(service, name, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vals == nil {
		f.vals = map[[2]string]string{}
	}
	f.vals[[2]string{service, name}] = value
	return nil
}

// Get is the value under service and name, or ErrNotFound.
func (f *Fake) Get(service, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.vals[[2]string{service, name}]
	if !ok {
		return "", refuse("get", errMissing)
	}
	return v, nil
}

// Delete removes the secret under service and name, or is ErrNotFound.
func (f *Fake) Delete(service, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.vals[[2]string{service, name}]; !ok {
		return refuse("delete", errMissing)
	}
	delete(f.vals, [2]string{service, name})
	return nil
}
