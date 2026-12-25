//go:build linux

package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// walkBudget bounds the time spent sizing all caches together.
const walkBudget = 10 * time.Second

// Measure reads the disks of the sandbox this process runs in with
// statfs(2), and sizes the known caches on its root filesystem. Outside a
// sandbox it reads nothing.
func Measure(w Where) Snapshot {
	if !w.inSandbox() {
		return Snapshot{Source: "none", Problem: outsideProblem}
	}
	s := Snapshot{Source: "guest", MeasuredAt: w.Now}
	text, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		s.Problem = "マウントの一覧を読めなかったため、ゲストのディスクは不明です。"
		return s
	}
	seen := map[string]bool{}
	for _, m := range parseMounts(string(text)) {
		k := kindOf(m.point, m.fstype, m.source)
		if k == "" || k == GuestVolume && seen[m.device] {
			continue
		}
		if k == GuestDocker || k == GuestVolume {
			seen[m.device] = true
		}
		s.Filesystems = append(s.Filesystems, statfs(k, m.point))
	}
	if !has(s.Filesystems, GuestRoot) {
		return s
	}
	var root unix.Stat_t
	if unix.Stat("/", &root) != nil {
		return s
	}
	deadline := time.Now().Add(walkBudget)
	for _, c := range caches {
		if size, ok := sizeOf(cacheDir(c, w), uint64(root.Dev), deadline); ok {
			size.ID = c.id
			s.Caches = append(s.Caches, size)
		}
	}
	return s
}

func statfs(k Kind, point string) Filesystem {
	f := Filesystem{Kind: k}
	var st unix.Statfs_t
	if unix.Statfs(point, &st) != nil {
		return f
	}
	unit := uint64(st.Frsize)
	if unit == 0 {
		unit = uint64(st.Bsize)
	}
	if st.Blocks >= st.Bfree && unit > 0 && st.Blocks < (1<<57)/unit {
		f.Bytes = newAmount(st.Blocks*unit, (st.Blocks-st.Bfree)*unit, st.Bavail*unit)
	}
	if st.Files >= st.Ffree {
		f.Inodes = newAmount(st.Files, st.Files-st.Ffree, st.Ffree)
	}
	return f
}

// sizeOf adds up the blocks under dir on the filesystem dev, reading
// metadata only and following no symbolic link. A file that also has a
// link outside dir is left out, since emptying dir would not free it. ok is
// false when dir is missing or on another filesystem, such as the host's.
// The size is unknown when dir cannot be read or nothing worth showing was
// added up in time, and partial when only some of it could be read.
func sizeOf(dir string, dev uint64, deadline time.Time) (size CacheSize, ok bool) {
	info, err := os.Lstat(dir)
	if dir == "" || err != nil && errors.Is(err, fs.ErrNotExist) {
		return size, false
	}
	if err != nil {
		return size, true
	}
	if st, isStat := info.Sys().(*syscall.Stat_t); !info.IsDir() || !isStat || uint64(st.Dev) != dev {
		return size, false
	}
	type inode struct{ dev, ino uint64 }
	links := map[inode]uint64{}
	var total uint64
	unknown := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			unknown = unknown || path == dir
			size.Partial = true
			return nil
		}
		if time.Now().After(deadline) {
			size.Partial = true
			unknown = unknown || total < smallCache
			return fs.SkipAll
		}
		fi, err := d.Info()
		if err != nil {
			size.Partial = true
			return nil
		}
		st, isStat := fi.Sys().(*syscall.Stat_t)
		if !isStat {
			size.Partial = true
			return nil
		}
		if d.IsDir() && uint64(st.Dev) != dev {
			return fs.SkipDir
		}
		if n := uint64(st.Nlink); !d.IsDir() && n > 1 {
			k := inode{uint64(st.Dev), st.Ino}
			links[k]++
			if links[k] < n {
				return nil
			}
		}
		total += uint64(st.Blocks) * 512
		return nil
	})
	if unknown {
		return CacheSize{}, true
	}
	size.Bytes = &total
	return size, true
}
