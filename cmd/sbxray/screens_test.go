package main

// The TUI images of the READMEs, drawn by the TUI itself: a model over a
// small example project and a fake sbx, rendered to SVG.

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kotarotaniguchi0523/sbxray/internal/live"
	"github.com/kotarotaniguchi0523/sbxray/internal/loader"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/tui"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

var screens = map[string]struct {
	width, height int
	keys          []tea.KeyPressMsg
	altEn, altJa  string
}{
	"overview": {width: 100, height: 26,
		altEn: "sbxray TUI: the Overview manifest compares declarations with a running sandbox",
		altJa: "sbxray の TUI：概要（宣言と稼働中の sandbox の照合）"},
	// Enter on the drifted agent opens that drift in Risk.
	"risk": {width: 132, height: 28, keys: []tea.KeyPressMsg{{Code: 'j', Text: "j"}, {Code: tea.KeyEnter}},
		altEn: "sbxray TUI: the Risk list beside the drift detail",
		altJa: "sbxray の TUI：リスク一覧とズレの詳細"},
}

//declscope:shared // docs_test.go embeds it in the READMEs
func screenComponent(t *testing.T, name string, ja bool) (string, error) {
	s, ok := screens[name]
	if !ok {
		return "", fmt.Errorf("unknown screen %q", name)
	}
	m := demoTUI(t)
	m.Update(tea.WindowSizeMsg{Width: s.width, Height: s.height})
	frame := m.Render()
	for _, k := range s.keys {
		m.Update(k)
		frame = m.Render()
	}
	for _, theme := range []string{"dark", "light"} {
		image, err := drawSVG(frame, s.width, s.height, themes[theme])
		if err != nil {
			return "", fmt.Errorf("screen %s: %w", name, err)
		}
		file := filepath.Join("..", "..", "docs", "images", "tui-"+name+"-"+theme+".svg")
		have, err := os.ReadFile(file)
		if err != nil && !updateGenerated {
			return "", err
		}
		golden(t, file, string(have), image)
	}
	return fmt.Sprintf(`<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/tui-%s-dark.svg">
  <img alt="%s" src="docs/images/tui-%s-light.svg">
</picture>
`, name, pick(ja, s.altEn, s.altJa), name), nil
}

type demoSbx map[string]string

func (d demoSbx) Run(_ context.Context, args ...string) ([]byte, error) {
	out, ok := d[strings.TrimSuffix(strings.Join(args, " "), " --no-input")]
	if !ok {
		return nil, errors.New("unexpected sbx command")
	}
	return []byte(out), nil
}

func demoTUI(t *testing.T) *tui.Model {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(home, "proj")
	if err := os.MkdirAll(filepath.Join(proj, "web-app"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"sbxenv.yaml": `schemaVersion: "1"
name: web-app
agent: claude
workspace: ./web-app
ports:
  - {sandbox: 3000, host: 4000}
secrets:
  github:
    command: gh auth token
`,
		"sbxenv.api.yaml": "schemaVersion: \"1\"\nname: api\nagent: codex\n",
	} {
		if err := os.WriteFile(filepath.Join(proj, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const noSecrets = `{"secrets": [], "custom_secrets": [], "shadowed_services": [], "env_only_count": 0}`
	sbx := demoSbx{
		"ls --json": `[{"name": "web-app", "id": "sbx_1", "agent": "codex", "status": "running", "mounts": [], "workspaces": [` + strconv.Quote(filepath.Join(proj, "web-app")) + `],
  "ports": [{"host_ip": "127.0.0.1", "host_port": 4000, "sandbox_port": 3000, "protocol": "tcp"}], "created_at": "2026-11-01T09:00:00Z", "last_used_at": "2026-11-19T09:00:00Z"},
 {"name": "orphan", "id": "sbx_2", "agent": "claude", "status": "stopped", "mounts": [], "workspaces": ["/srv/orphan"], "ports": [], "created_at": "2026-10-01T09:00:00Z", "last_used_at": "2026-10-01T09:00:00Z"}]`,
		"policy ls web-app --json":           `{"rules": [{"id": "r1", "name": "manual", "policy_id": "p1", "scope": "sandbox", "applies_to": "web-app", "resource_type": "network", "decision": "allow", "resources": ["api.example.com"], "origin": "local", "layer": "local", "status": "active", "editable": true, "provenance": {"created_via": "added"}, "actions": []}]}`,
		"policy ls orphan --json":            `{"rules": []}`,
		"secret ls --sandbox web-app --json": noSecrets,
		"secret ls --sandbox orphan --json":  noSecrets,
		"mcp ls --json":                      `[]`,
	}
	resolve := planResolver(nil, home, nil, sbxenv.RedactHome)
	show := func(s string) string { return sbxenv.ShortenHome(s, home) }
	targets, snap := live.Discover(context.Background(), live.DiscoverRequest{
		WorkDir: proj, Runner: sbx, Show: show, Redaction: sbxenv.RedactHome,
		Resolve: func(g live.Group) (*sbxenv.Plan, error) {
			return resolve(loader.Request{Paths: g.Paths, WorkDir: g.Dir, HomeDir: home})
		},
	})
	if len(targets) != 3 {
		t.Fatalf("the example has %d targets, want 3: %s", len(targets), snap.Problem)
	}
	return tui.NewTargets(targets, snap.Reason(sbxenv.RedactHome, show), false)
}

type theme struct {
	ground, bar, border, caption, ink string
	// colors maps the SGR colours the TUI's palette uses.
	colors map[int]string
}

var themes = map[string]theme{
	"dark": {"#15171c", "#1c1f26", "#2a2e38", "#8b93a7", "#d6d9e0",
		map[int]string{31: "#e06c75", 33: "#e5c07b", 34: "#61afef", 90: "#7f848e"}},
	"light": {"#ffffff", "#f3f4f6", "#d0d7de", "#57606a", "#1f2328",
		map[int]string{31: "#cf222e", 33: "#9a6700", 34: "#0969da", 90: "#6e7781"}},
}

type cellStyle struct {
	color                    int
	bold, underline, reverse bool
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// drawSVG draws a frame cell by cell, so wide characters keep their
// columns whatever font the reader has. A style or an escape sequence it
// does not know, or a line outside the frame, is an error: the image must
// not silently differ from the terminal.
func drawSVG(frame string, width, height int, th theme) (string, error) {
	const cw, lh, left, top = 8.4, 18, 16, 40
	w, h := int(cw*float64(width))+2*left, top+lh*height+12
	b := &strings.Builder{}
	fmt.Fprintf(b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">
<style>text{font-family:"DejaVu Sans Mono","Menlo","Consolas","Noto Sans Mono CJK JP","Noto Sans CJK JP","Hiragino Sans",monospace;font-size:14px;white-space:pre}</style>
<rect width="%d" height="%d" rx="10" fill="%s" stroke="%s"/>
<path d="M10 0H%dA10 10 0 0 1 %d 10V28H0V10A10 10 0 0 1 10 0Z" fill="%s"/>
<circle cx="18" cy="14" r="5.5" fill="#ff5f57"/>
<circle cx="36" cy="14" r="5.5" fill="#febc2e"/>
<circle cx="54" cy="14" r="5.5" fill="#28c840"/>
<text x="%d" y="18.5" text-anchor="middle" fill="%s" style="font-size:12px">sbxray</text>
`, w, h, w, h, w, h, th.ground, th.border, w-10, w, th.bar, w/2, th.caption)
	lines := strings.Split(frame, "\n")
	if len(lines) > height {
		return "", fmt.Errorf("the frame has %d lines, the terminal %d", len(lines), height)
	}
	var st cellStyle
	for row, line := range lines {
		if got := ansi.StringWidth(line); got > width {
			return "", fmt.Errorf("line %d is %d columns wide, the terminal %d", row+1, got, width)
		}
		col, y := 0, top+lh*row
		draw := func(s string) error {
			if strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\ufffd' }) {
				return fmt.Errorf("line %d has an unexpected control character: %q", row+1, s)
			}
			if s == "" {
				return nil
			}
			fill, start := th.ink, col
			if st.color != 0 {
				fill = th.colors[st.color]
			}
			ground := ""
			if st.reverse {
				fill, ground = th.ground, fill
			}
			// One tspan per character: some renderers ignore a list of
			// positions on one element and close the gaps.
			text := ""
			for _, r := range s {
				n := ansi.StringWidth(string(r))
				if r != ' ' {
					text += fmt.Sprintf(`<tspan x="%.1f">%s</tspan>`, left+cw*float64(col), html.EscapeString(string(r)))
				}
				col += n
			}
			x, span := left+cw*float64(start), cw*float64(col-start)
			if ground != "" {
				fmt.Fprintf(b, "<rect x=\"%.1f\" y=\"%d\" width=\"%.1f\" height=\"%d\" fill=\"%s\"/>\n", x, y, span, lh, ground)
			}
			if st.underline {
				fmt.Fprintf(b, "<rect x=\"%.1f\" y=\"%d\" width=\"%.1f\" height=\"1\" fill=\"%s\"/>\n", x, y+16, span, fill)
			}
			if text != "" {
				weight := ""
				if st.bold {
					weight = ` font-weight="bold"`
				}
				fmt.Fprintf(b, "<text y=\"%.1f\" fill=\"%s\"%s>%s</text>\n", float64(y)+13.5, fill, weight, text)
			}
			return nil
		}
		at := 0
		for _, m := range sgr.FindAllStringSubmatchIndex(line, -1) {
			if err := draw(line[at:m[0]]); err != nil {
				return "", err
			}
			at = m[1]
			for _, code := range strings.Split(line[m[2]:m[3]], ";") {
				n, _ := strconv.Atoi(code)
				switch {
				case n == 0:
					st = cellStyle{}
				case n == 1:
					st.bold = true
				case n == 4:
					st.underline = true
				case n == 7:
					st.reverse = true
				case n == 22:
					st.bold = false
				case n == 24:
					st.underline = false
				case n == 27:
					st.reverse = false
				case n == 39:
					st.color = 0
				case th.colors[n] != "":
					st.color = n
				default:
					return "", fmt.Errorf("the image cannot show the style SGR %d", n)
				}
			}
		}
		if err := draw(line[at:]); err != nil {
			return "", err
		}
	}
	b.WriteString("</svg>\n")
	return b.String(), nil
}

func TestDrawSVGRefusesWhatItCannotShow(t *testing.T) {
	t.Parallel()
	for name, frame := range map[string]string{
		"too wide": "端末端末", "too tall": "a\nb\nc", "unknown style": "\x1b[35mx", "cursor movement": "\x1b[2Jx",
	} {
		if _, err := drawSVG(frame, 7, 2, themes["dark"]); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	got, err := drawSVG("端\x1b[1;34m<a\x1b[m", 7, 2, themes["dark"])
	if err != nil || !strings.Contains(got, `<text y="53.5" fill="#61afef" font-weight="bold"><tspan x="32.8">&lt;</tspan><tspan x="41.2">a</tspan></text>`) {
		t.Errorf("%v\n%s", err, got)
	}
}
