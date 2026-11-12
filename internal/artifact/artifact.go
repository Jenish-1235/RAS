// Package artifact keeps the builds handed to RAS, each in a file named by
// the SHA-256 of its bytes. The name is the check: a build can't be swapped
// for another without its name changing.
package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Store is a directory of builds. It is safe for concurrent use: a build is
// written under a temporary name and renamed into place.
type Store struct {
	dir string
}

// tooLarge is a build over the limit it was given: the sender's to fix,
// which TooLarge says to whoever asks.
type tooLarge struct{ limit int64 }

func (t tooLarge) Error() string  { return fmt.Sprintf("the build is larger than %d MB", t.limit>>20) }
func (t tooLarge) TooLarge() bool { return true }

// Open returns the store in dir, creating the directory if it is missing.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("open the build store: %w", err)
	}
	return &Store{dir: dir}, nil
}

// Put stores what r yields, up to limit bytes, and returns its SHA-256 and
// size. Storing the same bytes twice keeps one copy.
func (s *Store) Put(r io.Reader, limit int64) (sum string, size int64, err error) {
	incoming, err := os.CreateTemp(s.dir, "incoming-")
	if err != nil {
		return "", 0, err
	}
	// After a successful rename the temporary name is gone and this does nothing.
	defer os.Remove(incoming.Name())

	hash := sha256.New()
	size, err = io.Copy(io.MultiWriter(incoming, hash), io.LimitReader(r, limit+1))
	if size > limit {
		_ = incoming.Close()
		return "", 0, tooLarge{limit}
	}
	// The build is on disk before it has its name: a crash must never
	// leave a cut-short file under the hash of the whole one.
	if err == nil {
		err = incoming.Sync()
	}
	if closeErr := incoming.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", 0, fmt.Errorf("store the build: %w", err)
	}
	sum = hex.EncodeToString(hash.Sum(nil))
	if err := os.Rename(incoming.Name(), filepath.Join(s.dir, sum)); err != nil {
		return "", 0, fmt.Errorf("store the build: %w", err)
	}
	return sum, size, nil
}

// Has reports whether the store holds the build named sum.
func (s *Store) Has(sum string) bool {
	if !named(sum) {
		return false
	}
	_, err := os.Stat(filepath.Join(s.dir, sum))
	return err == nil
}

// Open returns the bytes of the build named sum.
func (s *Store) Open(sum string) (io.ReadCloser, error) {
	if !named(sum) {
		return nil, errors.New("a build is named by 64 hex characters")
	}
	return os.Open(filepath.Join(s.dir, sum))
}

// named reports whether sum looks like a SHA-256, so it can't be a path.
func named(sum string) bool {
	raw, err := hex.DecodeString(sum)
	return err == nil && len(raw) == sha256.Size
}
