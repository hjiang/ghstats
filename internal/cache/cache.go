// Package cache is a read-through, namespaced disk cache for raw API
// payloads. Entries are stored as plain files under
//
//	<root>/<namespace>/<sha256(key)>.bin
//
// Bytes-in, bytes-out: the cache never inspects payload contents.
package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// Cache is a namespaced read-through disk cache.
//
// Invariants:
//   - Root directory exists and is writable for the process lifetime.
//   - A namespace string is a single path segment (no separators).
//   - Stored entries are opaque byte blobs.
type Cache struct {
	root string
}

// Open returns a Cache rooted at dir. The directory is created if absent.
func Open(dir string) (*Cache, error) {
	if dir == "" {
		return nil, fmt.Errorf("cache.Open: empty dir")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("cache.Open: %w", err)
	}
	return &Cache{root: dir}, nil
}

// GetOrFetch returns the cached payload for (namespace, key) if present
// and readable. Otherwise it calls fetch, stores the result, and returns
// it. A corrupted on-disk entry is treated as a miss.
//
// Precondition: namespace and key are non-empty.
func (c *Cache) GetOrFetch(
	ctx context.Context, namespace, key string, fetch func() ([]byte, error),
) ([]byte, error) {
	if namespace == "" || key == "" {
		return nil, fmt.Errorf("cache.GetOrFetch: empty namespace or key")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	p := c.path(namespace, key)
	if data, ok := readIfValid(p); ok {
		return data, nil
	}

	data, err := fetch()
	if err != nil {
		return nil, fmt.Errorf("cache: fetch %s/%s: %w", namespace, key, err)
	}
	if err := writeAtomic(p, data); err != nil {
		return nil, fmt.Errorf("cache: write %s/%s: %w", namespace, key, err)
	}
	return data, nil
}

// Invalidate removes every entry in the given namespace. An empty
// namespace string clears the entire cache.
func (c *Cache) Invalidate(namespace string) error {
	target := c.root
	if namespace != "" {
		target = filepath.Join(c.root, namespace)
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("cache.Invalidate: %w", err)
	}
	// Recreate root so subsequent writes still work.
	return os.MkdirAll(c.root, 0o755)
}

func (c *Cache) path(namespace, key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.root, namespace, hex.EncodeToString(sum[:])+".bin")
}

// On-disk framing: 4-byte magic + 32-byte SHA-256(payload) + payload.
// Validating the checksum on read turns any tampering, partial write,
// or bit-rot into a transparent cache miss.
var magic = []byte("GHSC")

const headerLen = 4 + sha256.Size

// readIfValid returns (data, true) iff the file exists, has the
// expected magic header, and its payload checksum matches. Any other
// outcome is treated as a miss.
func readIfValid(path string) ([]byte, bool) {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < headerLen || !bytes.Equal(raw[:4], magic) {
		return nil, false
	}
	payload := raw[headerLen:]
	got := sha256.Sum256(payload)
	if !bytes.Equal(raw[4:headerLen], got[:]) {
		return nil, false
	}
	return payload, true
}

// writeAtomic writes magic + checksum + data via a temp file + rename
// so a crash mid-write never leaves a half-written cache entry.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	framed := make([]byte, 0, headerLen+len(data))
	framed = append(framed, magic...)
	framed = append(framed, sum[:]...)
	framed = append(framed, data...)

	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(framed); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}
