package cache_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hjiang/ghstats/internal/cache"
)

// fetcher returns a function that records how many times it was called.
func counter(payload []byte, err error) (func() ([]byte, error), *int) {
	n := 0
	return func() ([]byte, error) {
		n++
		return payload, err
	}, &n
}

// mustOpen returns a Cache rooted at a fresh temp dir. Fails the test
// immediately on error so callers can omit the error check.
func mustOpen(t *testing.T) *cache.Cache {
	t.Helper()
	c, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	return c
}

func TestGetOrFetch_MissThenHit(t *testing.T) {
	t.Parallel()
	c := mustOpen(t)

	want := []byte(`{"ok":true}`)
	fn, calls := counter(want, nil)

	got, err := c.GetOrFetch(t.Context(), "prs", "k1", fn)
	if err != nil {
		t.Fatalf("first GetOrFetch: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("first got = %q, want %q", got, want)
	}
	if *calls != 1 {
		t.Fatalf("first call: fetcher invoked %d times, want 1", *calls)
	}

	got2, err := c.GetOrFetch(t.Context(), "prs", "k1", fn)
	if err != nil {
		t.Fatalf("second GetOrFetch: %v", err)
	}
	if string(got2) != string(want) {
		t.Fatalf("second got = %q, want %q", got2, want)
	}
	if *calls != 1 {
		t.Fatalf("second call: fetcher invoked %d times, want still 1 (cache hit)", *calls)
	}
}

func TestGetOrFetch_FetcherErrorIsPropagated(t *testing.T) {
	t.Parallel()
	c := mustOpen(t)

	boom := errors.New("api exploded")
	fn, _ := counter(nil, boom)

	_, err := c.GetOrFetch(t.Context(), "prs", "k1", fn)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want wraps %v", err, boom)
	}
}

func TestInvalidate_OnlyAffectsNamedNamespace(t *testing.T) {
	t.Parallel()
	c := mustOpen(t)

	fnA, callsA := counter([]byte("A"), nil)
	fnB, callsB := counter([]byte("B"), nil)

	if _, err := c.GetOrFetch(t.Context(), "prs", "k", fnA); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetOrFetch(t.Context(), "commits", "k", fnB); err != nil {
		t.Fatal(err)
	}

	if err := c.Invalidate("prs"); err != nil {
		t.Fatalf("Invalidate: %v", err)
	}

	// "prs" should re-fetch.
	if _, err := c.GetOrFetch(t.Context(), "prs", "k", fnA); err != nil {
		t.Fatal(err)
	}
	if *callsA != 2 {
		t.Fatalf("prs fetcher calls = %d, want 2 (re-fetch after invalidate)", *callsA)
	}
	// "commits" should still be cached.
	if _, err := c.GetOrFetch(t.Context(), "commits", "k", fnB); err != nil {
		t.Fatal(err)
	}
	if *callsB != 1 {
		t.Fatalf("commits fetcher calls = %d, want 1 (untouched)", *callsB)
	}
}

func TestInvalidate_All(t *testing.T) {
	t.Parallel()
	c := mustOpen(t)
	fn, calls := counter([]byte("X"), nil)
	if _, err := c.GetOrFetch(t.Context(), "prs", "k", fn); err != nil {
		t.Fatal(err)
	}
	if err := c.Invalidate(""); err != nil {
		t.Fatalf("Invalidate(\"\"): %v", err)
	}
	if _, err := c.GetOrFetch(t.Context(), "prs", "k", fn); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 {
		t.Fatalf("calls = %d, want 2", *calls)
	}
}

// A corrupted cache file must not poison future runs. The cache should
// treat unreadable entries as a miss and re-fetch.
func TestCorruptedFile_TreatedAsMiss(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c, err := cache.Open(dir)
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}

	fn, calls := counter([]byte("fresh"), nil)
	if _, err := c.GetOrFetch(t.Context(), "prs", "k1", fn); err != nil {
		t.Fatal(err)
	}

	// Corrupt every regular file under the cache dir.
	err = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			return os.WriteFile(p, []byte("\x00not-json"), 0o600)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("corrupt: %v", err)
	}

	got, err := c.GetOrFetch(t.Context(), "prs", "k1", fn)
	if err != nil {
		t.Fatalf("after corruption: %v", err)
	}
	if string(got) != "fresh" {
		t.Fatalf("got = %q, want %q (re-fetched)", got, "fresh")
	}
	if *calls != 2 {
		t.Fatalf("calls = %d, want 2 (initial + recovery)", *calls)
	}

	// After recovery, the new entry must be valid (no extra fetch).
	got, err = c.GetOrFetch(t.Context(), "prs", "k1", fn)
	if err != nil {
		t.Fatalf("post-recovery: %v", err)
	}
	if string(got) != "fresh" {
		t.Fatalf("post-recovery got = %q, want %q", got, "fresh")
	}
	if *calls != 2 {
		t.Fatalf("post-recovery calls = %d, want 2 (cache hit)", *calls)
	}
}

func TestKeysAreNamespaceIsolated(t *testing.T) {
	t.Parallel()
	c := mustOpen(t)

	fnA, _ := counter([]byte("A"), nil)
	fnB, callsB := counter([]byte("B"), nil)

	if _, err := c.GetOrFetch(t.Context(), "prs", "same-key", fnA); err != nil {
		t.Fatal(err)
	}
	// Same key, different namespace — must NOT hit fnA's cached value.
	got, err := c.GetOrFetch(t.Context(), "commits", "same-key", fnB)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "B" {
		t.Fatalf("got = %q, want %q", got, "B")
	}
	if *callsB != 1 {
		t.Fatalf("calls = %d, want 1", *callsB)
	}
}
