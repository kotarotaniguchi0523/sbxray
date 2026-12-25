// Package tui runs the real sbxray binary in a real pseudo terminal
// (Microsoft tui-test) and checks what a user sees: layout, keys, wide
// characters, colours, and escaping. Every test owns its HOME, its copy of
// the example project, and its terminal session, so tests run in parallel.
//
//declscope:shared // the terminal harness that every test file of this package drives
package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tuitest "github.com/microsoft/tui-test/bindings/go"
	"github.com/microsoft/tui-test/bindings/go/tuitesttest"
)

// binary is the sbxray that TestMain builds for this run.
//
//declscope:private // only start runs it
var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "sbxray-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "sbxray")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "./cmd/sbxray")
	build.Dir = repoRoot()
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build sbxray: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// repoRoot is the module root that holds cmd/sbxray and testdata.
func repoRoot() string {
	wd, _ := os.Getwd()
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

// launch describes one run of the binary.
type launch struct {
	cols, rows uint16
	args       []string
	color      bool
	files      map[string]string
	// auto starts the binary without positional arguments, so it discovers sandboxes.
	auto bool
	// sbx maps "ARGS" of an sbx command to the JSON it prints; {{PROJ}} is
	// replaced by the project directory. Nil means sbx is not installed.
	sbx map[string]string
}

// screen is a running sbxray in its own terminal.
type screen struct {
	t    *testing.T
	term *tuitest.Client
}

// start copies testdata/layered into HOME/proj, starts the binary there,
// and waits for the first frame.
func start(t *testing.T, l launch) *screen {
	t.Helper()
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	if err := os.CopyFS(proj, os.DirFS(filepath.Join(repoRoot(), "testdata", "layered"))); err != nil {
		t.Fatal(err)
	}
	for name, content := range l.files {
		if err := os.WriteFile(filepath.Join(proj, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if l.rows == 0 {
		l.rows = 40
	}
	path := os.Getenv("PATH")
	switch {
	case l.auto:
		// Only the fake sbx (or none) and the tools its script needs.
		path = "/usr/bin:/bin"
		if l.sbx != nil {
			path = fakeSbx(t, proj, l.sbx) + ":" + path
		}
	case l.args == nil:
		l.args = []string{"base.sbxenv.yaml", "local.sbxenv.yaml"}
	}
	env := map[string]string{
		"HOME": home, "PATH": path, "LANG": "C.UTF-8",
		"NO_COLOR": "", "TERM": "xterm-256color", "COLORTERM": "truecolor",
	}
	if !l.color {
		env["NO_COLOR"] = "1"
	}
	term := tuitesttest.New(t, tuitesttest.Options{
		Program: binary,
		Args:    l.args,
		Spawn: tuitest.SpawnOptions{
			Cols: tuitest.Ptr(l.cols), Rows: tuitest.Ptr(l.rows),
			Cwd: proj, Env: env, WaitReady: tuitest.Ptr(false),
		},
	})
	s := &screen{t: t, term: term}
	s.expect("sbxray")
	s.idle()
	return s
}

// fakeSbx writes an executable "sbx" that prints fixture JSON for the
// read-only commands sbxray runs, and fails on anything else.
//
//declscope:private // tests describe sbx through launch.sbx; start installs it
func fakeSbx(t *testing.T, proj string, outputs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	var script strings.Builder
	script.WriteString("#!/bin/sh\nargs=\"$*\"\nargs=\"${args% --no-input}\"\ncase \"$args\" in\n")
	i := 0
	for args, out := range outputs {
		f := filepath.Join(dir, fmt.Sprintf("out%d.json", i))
		i++
		if err := os.WriteFile(f, []byte(strings.ReplaceAll(out, "{{PROJ}}", proj)), 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&script, "  %q) cat %q ;;\n", args, f)
	}
	script.WriteString("  *) echo \"unexpected: $args\" >&2; exit 1 ;;\nesac\n")
	if err := os.WriteFile(filepath.Join(dir, "sbx"), []byte(script.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// idle waits for the screen to stop changing.
//
//declscope:private // tests wait through press, settle and snapshot, which call it
func (s *screen) idle() {
	s.t.Helper()
	if err := s.term.WaitIdle(tuitest.WaitOptions{Timeout: tuitest.Ptr(5 * time.Second)}); err != nil {
		s.t.Fatalf("wait idle: %v", err)
	}
}

// press sends keys one at a time. WaitIdle alone returns at once when the
// screen has not started to change yet, so each key first waits for the
// screen to differ from before the key (or a short grace period for keys
// that change nothing), then for it to settle.
func (s *screen) press(keys ...string) {
	s.t.Helper()
	for _, k := range keys {
		before := s.text()
		if err := s.term.Press(k); err != nil {
			s.t.Fatalf("press %q: %v", k, err)
		}
		s.settle(before)
	}
}

// quit waits for process exit before reading the final terminal output.
func (s *screen) quit() string {
	s.t.Helper()
	if err := s.term.Press("q"); err != nil {
		s.t.Fatal(err)
	}
	if err := s.term.WaitExit(tuitest.WaitOptions{Timeout: tuitest.Ptr(10 * time.Second)}); err != nil {
		s.t.Fatal(err)
	}
	state, err := s.term.State()
	if err != nil {
		s.t.Fatal(err)
	}
	if state.Exited == nil || *state.Exited != 0 {
		s.t.Fatalf("unexpected exit status: %v", state.Exited)
	}
	full, err := s.term.Text(tuitest.TextOptions{Full: true})
	if err != nil {
		s.t.Fatal(err)
	}
	return full
}

// settle waits for the screen to differ from before (or a short grace
// period for input that changes nothing), then for it to stop changing.
func (s *screen) settle(before string) {
	s.t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if s.text() != before {
			break
		}
	}
	s.idle()
}

// click presses and releases the left button on the first cell of the
// first occurrence of text. The press is written as the SGR mouse sequence
// a terminal sends (1-based coordinates): tui-test v0.1.1's Mouse.Click
// fails on linux/amd64 with "null native string with nonzero length".
func (s *screen) click(text string) {
	s.t.Helper()
	s.clickAt(text, s.locations(text))
}

// clickMatch clicks the first match of a regular expression, for rows whose
// columns are separated by padding of no fixed width.
func (s *screen) clickMatch(pattern string) {
	s.t.Helper()
	s.clickAt(pattern, s.matches(pattern))
}

//declscope:private // click and clickMatch locate the text, then call it
func (s *screen) clickAt(text string, loc []tuitest.TextMatch) {
	s.t.Helper()
	if len(loc) == 0 {
		s.t.Fatalf("click %q: not on screen\n%s", text, s.text())
	}
	x, y := loc[0].Start.Column+1, loc[0].Start.Row+1
	before := s.text()
	if err := s.term.Write(fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x, y, x, y)); err != nil {
		s.t.Fatalf("click %q: %v", text, err)
	}
	s.settle(before)
}

// expect waits until text is visible.
func (s *screen) expect(text string) {
	s.t.Helper()
	s.expectText(text, false)
}

// expectMatch waits until a regular expression matches within one row.
func (s *screen) expectMatch(pattern string) {
	s.t.Helper()
	s.expectText(pattern, true)
}

//declscope:private // expect and expectMatch wait through it
func (s *screen) expectText(text string, regex bool) {
	s.t.Helper()
	err := s.term.GetByText(text, tuitest.TextSelectorOptions{Regex: regex}).First().
		Expect(tuitest.LocatorExpectOptions{Timeout: tuitest.Ptr(10 * time.Second)})
	if err != nil {
		s.t.Fatalf("expected %q on screen: %v\n%s", text, err, s.text())
	}
}

// gone waits until text is no longer visible.
func (s *screen) gone(text string) {
	s.t.Helper()
	err := s.term.GetByText(text, tuitest.TextSelectorOptions{}).First().
		Wait(tuitest.LocatorWaitOptions{State: tuitest.Hidden, Timeout: tuitest.Ptr(5 * time.Second)})
	if err != nil {
		s.t.Fatalf("expected %q to disappear: %v\n%s", text, err, s.text())
	}
}

func (s *screen) text() string {
	s.t.Helper()
	text, err := s.term.Text(tuitest.TextOptions{})
	if err != nil {
		s.t.Fatalf("read screen: %v", err)
	}
	return text
}

func (s *screen) lines() []string { return strings.Split(s.text(), "\n") }

// locations returns where text is drawn (row and column of each match).
func (s *screen) locations(text string) []tuitest.TextMatch {
	s.t.Helper()
	return s.find(text, false)
}

// matches returns where a regular expression matches within one row.
func (s *screen) matches(pattern string) []tuitest.TextMatch {
	s.t.Helper()
	return s.find(pattern, true)
}

//declscope:private // locations and matches query through it
func (s *screen) find(text string, regex bool) []tuitest.TextMatch {
	s.t.Helper()
	locs, err := s.term.GetByText(text, tuitest.TextSelectorOptions{Regex: regex}).Locations()
	if err != nil {
		s.t.Fatalf("locate %q: %v", text, err)
	}
	return locs
}

// styled returns the runs of text drawn with style.
func (s *screen) styled(style tuitest.TextStyle) []tuitest.TextMatch {
	s.t.Helper()
	locs, err := s.term.GetByStyle(style, tuitest.StyleSelectorOptions{}).Locations()
	if err != nil {
		s.t.Fatalf("locate style: %v", err)
	}
	return locs
}

// activeView returns the tab label underlined on the first row; the other
// tabs are only muted.
func activeView(t *testing.T, s *screen) string {
	t.Helper()
	var active []string
	for _, l := range s.styled(tuitest.TextStyle{UnderlineStyle: tuitest.Ptr(tuitest.UnderlineSingle)}) {
		if l.Start.Row == 0 {
			active = append(active, strings.TrimSpace(l.Text))
		}
	}
	if len(active) != 1 {
		t.Errorf("underlined tabs %q, want exactly one", active)
		return ""
	}
	return active[0]
}

// separators returns the rows that draw the column between two panes, and
// the columns it was found in.
func (s *screen) separators() (rows int, columns map[uint32]bool) {
	s.t.Helper()
	columns = map[uint32]bool{}
	for _, l := range s.locations(" | ") {
		rows++
		columns[l.Start.Column+1] = true
	}
	return rows, columns
}

// styleChange is one entry of a style snapshot: the attributes that change
// at a cell. Absent fields are unchanged.
type styleChange struct {
	Row, Col int
	FG, BG   string
	Inverse  *bool
}

// styles reads the style changes recorded in a passing style snapshot.
// Cells() is avoided on purpose: in tui-test v0.1.1 it can crash the Go
// runtime when a goroutine stack shrinks, which happens under t.Parallel.
func (s *screen) styles(name string) []styleChange {
	s.t.Helper()
	raw, err := os.ReadFile(filepath.Join("__snapshots__", name+".snap"))
	if err != nil {
		s.t.Fatal(err)
	}
	text := string(raw)
	start := strings.Index(text, "\n{")
	if start < 0 {
		s.t.Fatalf("snapshot %s has no style section", name)
	}
	var doc struct {
		Colors map[string]map[string]any `json:"colors"`
	}
	if err := json.Unmarshal([]byte(text[start+1:]), &doc); err != nil {
		s.t.Fatalf("parse style section of %s: %v", name, err)
	}
	var out []styleChange
	for pos, attrs := range doc.Colors {
		var c styleChange
		fmt.Sscanf(pos, "%d,%d", &c.Col, &c.Row)
		if v, ok := attrs["fg"]; ok {
			c.FG = fmt.Sprint(v)
		}
		if v, ok := attrs["bg"]; ok {
			c.BG = fmt.Sprint(v)
		}
		if v, ok := attrs["inverse"].(bool); ok {
			c.Inverse = &v
		}
		out = append(out, c)
	}
	return out
}

func coloured(c styleChange) bool {
	return (c.FG != "" && c.FG != "default") || (c.BG != "" && c.BG != "default")
}

// snapshot compares the screen with __snapshots__/<name>.snap;
// UPDATE_SNAPSHOTS=1 rewrites the baseline.
func (s *screen) snapshot(name string, style bool) {
	s.t.Helper()
	s.idle()
	// Snapshots live in __snapshots__ under the working directory, which
	// go test sets to this package; SnapshotOptions.Cwd has no effect in
	// v0.1.1.
	result, err := s.term.ExpectSnapshot(name, tuitest.SnapshotOptions{
		Update: os.Getenv("UPDATE_SNAPSHOTS") == "1", IncludeStyle: style,
	})
	if err != nil {
		s.t.Fatalf("snapshot %s: %v", name, err)
	}
	if result == tuitest.SnapshotWritten && os.Getenv("CI") != "" {
		s.t.Fatalf("snapshot %s was missing; generate it locally with UPDATE_SNAPSHOTS=1 and commit it", name)
	}
}
