package disk

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Where is what Measure needs to know about its surroundings.
type Where struct {
	Now time.Time
	// Getenv reads the variables that tell a sandbox and move a cache.
	Getenv func(string) string
	// Home is the home directory; caches under it are skipped when empty.
	Home string
}

// inSandbox reports whether this process runs inside a sandbox, going by
// the variables sbx sets there. Their values are never shown.
func (w Where) inSandbox() bool {
	return w.Getenv("SANDBOX_NAME") != "" || w.Getenv("SANDBOX_VM_ID") != ""
}

//declscope:shared // measure_linux.go and measure_other.go both say so
const outsideProblem = "ゲストの中で実行していないため、ゲストのディスクは不明です。このマシンの / はゲストの / ではないので、測っていません。ゲストの中で実行するか、ゲストで取ったスナップショットを --snapshot で渡してください。"

type mount struct {
	device, point, fstype, source string
}

// parseMounts reads /proc/self/mountinfo (proc(5)). A later line hides an
// earlier one on the same mount point.
func parseMounts(text string) []mount {
	var out []mount
	at := map[string]int{}
	for _, line := range strings.Split(text, "\n") {
		left, right, ok := strings.Cut(line, " - ")
		l, r := strings.Fields(left), strings.Fields(right)
		if !ok || len(l) < 6 || len(r) < 2 {
			continue
		}
		m := mount{device: l[2], point: unescapeMount(l[4]), fstype: r[0], source: r[1]}
		if i, seen := at[m.point]; seen {
			out[i] = m
			continue
		}
		at[m.point] = len(out)
		out = append(out, m)
	}
	return out
}

// unescapeMount undoes the octal escapes (\040) of mountinfo.
func unescapeMount(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// kindOf says whose disk a mount is, or "" for one that is neither (tmpfs,
// proc, ...). sbx shares host directories over virtiofs, so a virtiofs
// mount is the host's even at /.
//
//declscope:shared // snapshot.go classifies df's rows the same way
func kindOf(point, fstype, source string) Kind {
	switch {
	case fstype == "virtiofs":
		return HostShared
	case point == "/":
		return GuestRoot
	case point == "/var/lib/docker":
		return GuestDocker
	case strings.HasPrefix(source, "/dev/"):
		return GuestVolume
	}
	return ""
}

// cacheDir is where c lives, or "" when that cannot be told.
func cacheDir(c cache, w Where) string {
	if filepath.IsAbs(c.dir) {
		return c.dir
	}
	if c.env != "" {
		if d := w.Getenv(c.env); filepath.IsAbs(d) {
			return filepath.Join(d, c.envSub)
		}
	}
	if d := w.Getenv("XDG_CACHE_HOME"); c.xdg && filepath.IsAbs(d) {
		return filepath.Join(d, c.dir)
	}
	switch {
	case !filepath.IsAbs(w.Home):
		return ""
	case c.xdg:
		return filepath.Join(w.Home, ".cache", c.dir)
	}
	return filepath.Join(w.Home, c.dir)
}
