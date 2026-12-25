package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The help must reach a real 80-column terminal line for line: a line that
// is too wide would wrap and shift the rest.
func TestHelpFitsAnEightyColumnTerminal(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join(repoRoot(), "cmd", "sbxray", "testdata", "help", "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no help goldens: %v", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".txt")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			s := start(t, launch{cols: 80, rows: 90, args: []string{"help", name}})
			s.expect("Exit codes:")
			var got []string
			for _, line := range s.lines() {
				got = append(got, strings.TrimRight(line, " "))
			}
			if text := strings.TrimRight(strings.Join(got, "\n"), "\n"); text != strings.TrimRight(string(want), "\n") {
				t.Errorf("the terminal shows:\n%s", text)
			}
		})
	}
}

func TestDiskReportOnARealTerminal(t *testing.T) {
	t.Parallel()
	s := start(t, launch{cols: 100, rows: 90, args: []string{"disk", "diagnose", "--snapshot", "df.txt"}, files: map[string]string{
		"df.txt": "Filesystem Type 1024-blocks Used Available Capacity Mounted on\n" +
			"overlay overlay 20971520 20520960 450560 98% /\nhost virtiofs 971350180 566480384 404869796 59% /work/app\n",
	}})
	s.expect("この診断の制限")
	s.snapshot("disk-report-100", false)
}
