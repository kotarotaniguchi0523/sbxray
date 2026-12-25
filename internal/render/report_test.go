package render_test

// The diagnosis reports, rendered from fixed input and compared with
// testdata/*.txt. `mise run generate:reports` accepts the current output; the
// commit hook never does, so a broken report cannot slip in.

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kotarotaniguchi0523/sbxray/internal/disk"
	"github.com/kotarotaniguchi0523/sbxray/internal/memory"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/text"
)

func reports(t *testing.T) map[string]string {
	t.Helper()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	n := func(v uint64) *uint64 { return &v }
	const gib = uint64(1) << 30
	df := func(s string) disk.Snapshot {
		out, err := disk.ParseSnapshot([]byte("Filesystem Type 1024-blocks Used Available Capacity Mounted on\n" + s +
			"Filesystem Type Inodes IUsed IFree IUse% Mounted on\noverlay overlay 1310720 93399 1217321 8% /\n"))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	full := df("overlay overlay 20971520 20520960 450560 98% /\n/dev/vdd ext4 10218772 840 9677260 1% /var/lib/docker\nhost virtiofs 971350180 566480384 404869796 59% /work/app\n")
	full.MeasuredAt = at
	full.Caches = []disk.CacheSize{{ID: "go-build", Bytes: n(3 * gib)}, {ID: "npm", Bytes: n(gib), Partial: true}, {ID: "uv"}}

	in := memory.Input{Now: at, LiveQueried: true, LiveAvailable: true,
		Host: memory.Host{Source: "test", TotalBytes: n(16 * gib), Swap: &memory.Swap{TotalBytes: 2 * gib, UsedBytes: gib}, Pressure: memory.PressureCritical},
		Entries: []memory.Entry{
			{Name: "web-app", Declared: true, Memory: "12g", MemorySet: true, Created: true, Status: "running", LastUsedAt: "2026-12-20T00:00:00Z"},
			{Name: "端末\x1b[31m\u202eevil", Created: true, Status: "running", LastUsedAt: "2026-12-24T00:00:00Z"},
			{Name: "old", Declared: true, Created: true, Status: "stopped", LastUsedAt: "2026-11-01T00:00:00Z"},
		}}
	render := func(write func(*bytes.Buffer) error) string {
		var b bytes.Buffer
		if err := write(&b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	return map[string]string{
		"disk-full":       render(func(b *bytes.Buffer) error { return text.WriteDisk(b, disk.Diagnose(full)) }),
		"disk-unknown":    render(func(b *bytes.Buffer) error { return text.WriteDisk(b, disk.Diagnose(disk.Snapshot{Source: "none"})) }),
		"memory-pressure": render(func(b *bytes.Buffer) error { return text.WriteMemory(b, memory.Diagnose(in)) }),
		"memory-unknown":  render(func(b *bytes.Buffer) error { return text.WriteMemory(b, memory.Diagnose(memory.Input{Now: at})) }),
	}
}

func TestReportsMatchTheirGoldens(t *testing.T) {
	t.Parallel()
	for name, got := range reports(t) {
		file := filepath.Join("testdata", name+".txt")
		if os.Getenv("UPDATE_GENERATED") == "1" {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s changed; review it and run `mise run generate:reports`\n%s", name, got)
		}
	}
}

var heading = regexp.MustCompile(`^== \S.* ==$`)

func TestReportLayout(t *testing.T) {
	t.Parallel()
	for name, got := range reports(t) {
		lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if strings.Contains(got, "%!") || strings.Contains(got, "\n\n\n") || !strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n") {
			t.Errorf("%s has a formatting error or stray blank lines", name)
		}
		for i, line := range lines {
			if strings.TrimRight(line, " ") != line {
				t.Errorf("%s:%d ends with a space: %q", name, i+1, line)
			}
			if strings.ContainsFunc(line, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\ufffd' || r >= 0x202a && r <= 0x202e }) {
				t.Errorf("%s:%d has a raw control character: %q", name, i+1, line)
			}
			switch {
			case i == 0 || line == "":
			case strings.HasPrefix(line, "=="):
				if !heading.MatchString(line) || lines[i-1] != "" || i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "  ") {
					t.Errorf("%s:%d is a broken or empty section: %q", name, i+1, line)
				}
			case !strings.HasPrefix(line, "  "):
				t.Errorf("%s:%d is not indented under its section: %q", name, i+1, line)
			}
		}
	}
}
