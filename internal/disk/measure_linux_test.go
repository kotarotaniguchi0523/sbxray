//go:build linux

package disk

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSizeOf(t *testing.T) {
	t.Parallel()
	// Arrange: 1 MiB inside, 1 MiB linked twice inside, 1 MiB also linked
	// from outside, and a symbolic link to a large directory outside.
	root := t.TempDir()
	dir, outside := filepath.Join(root, "cache"), filepath.Join(root, "outside")
	data := bytes.Repeat([]byte("x"), 1<<20)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(dir, 0o755))
	must(os.MkdirAll(outside, 0o755))
	must(os.WriteFile(filepath.Join(dir, "a"), data, 0o644))
	must(os.WriteFile(filepath.Join(dir, "b"), data, 0o644))
	must(os.Link(filepath.Join(dir, "b"), filepath.Join(dir, "b2")))
	must(os.WriteFile(filepath.Join(outside, "c"), data, 0o644))
	must(os.Link(filepath.Join(outside, "c"), filepath.Join(dir, "c")))
	must(os.WriteFile(filepath.Join(outside, "d"), bytes.Repeat(data, 8), 0o644))
	must(os.Symlink(outside, filepath.Join(dir, "link")))
	var st syscall.Stat_t
	must(syscall.Stat(dir, &st))
	dev, later := uint64(st.Dev), time.Now().Add(time.Minute)

	// Act
	got, ok := sizeOf(dir, dev, later)

	// Assert
	if !ok || got.Partial || got.Bytes == nil || *got.Bytes < 2<<20 || *got.Bytes >= 3<<20 {
		t.Errorf("sizeOf = %+v (%v), want a little over 2 MiB", got, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err != nil {
		t.Errorf("measuring changed the cache: %v", err)
	}
	if got, ok := sizeOf(dir, dev, time.Now().Add(-time.Second)); !ok || got.Bytes != nil {
		t.Errorf("out of time: %+v (%v), want unknown", got, ok)
	}
	for name, try := range map[string]func() (CacheSize, bool){
		"another filesystem": func() (CacheSize, bool) { return sizeOf(dir, dev+1, later) },
		"missing":            func() (CacheSize, bool) { return sizeOf(filepath.Join(root, "none"), dev, later) },
		"symbolic link":      func() (CacheSize, bool) { return sizeOf(filepath.Join(dir, "link"), dev, later) },
		"no directory":       func() (CacheSize, bool) { return sizeOf("", dev, later) },
	} {
		if got, ok := try(); ok {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestStatfsOfAMissingPathIsUnknown(t *testing.T) {
	t.Parallel()
	if f := statfs(GuestRoot, filepath.Join(t.TempDir(), "none")); f.Bytes != nil || f.Inodes != nil {
		t.Errorf("filesystem = %+v", f)
	}
}
