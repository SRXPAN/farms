//go:build !windows

package vault

import (
	"os"
	"sync"
)

// Supported reports whether this system can protect the keys.
const Supported = false

var mu sync.Mutex

func seal([]byte, string) ([]byte, error)  { return nil, ErrUnsupported }
func unseal([]byte) ([]byte, error)        { return nil, ErrUnsupported }
func account() string                      { return "" }
func protect(string, string) error         { return ErrUnsupported }
func ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

// Restrict leaves a file to its owner. The mode of the file already says so here.
func Restrict(path string) error { return os.Chmod(path, 0o600) }

// Lock serialises changes of the parameters inside this process.
func Lock(string) (func(), error) {
	mu.Lock()
	return mu.Unlock, nil
}
