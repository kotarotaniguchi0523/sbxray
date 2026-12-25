package main

// The documents embed components (components.go). `mise run generate`
// (UPDATE_GENERATED=1) replaces their output, images included; without it
// these tests fail when a document differs from what the code draws now.

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kotarotaniguchi0523/sbxray/internal/render/tui"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

//declscope:shared // screens_test.go rewrites the images with it
var updateGenerated = os.Getenv("UPDATE_GENERATED") == "1"

const directiveEnd = "<!-- ::end -->"

// readmeComponents are all components, with those only a README can show.
func readmeComponents(t *testing.T) map[string]component {
	set := maps.Clone(components)
	set["screen"] = func(attrs map[string]string, ja bool) (string, error) { return screenComponent(t, attrs["name"], ja) }
	set["views"] = func(_ map[string]string, ja bool) (string, error) {
		var rows [][2]string
		for i, v := range tui.Views {
			name := fmt.Sprintf("`%d %s`", i+1, v.Name)
			rows = append(rows, [2]string{pick(ja, name+" ("+v.En+")", name), pick(ja, v.DescriptionEn, v.DescriptionJa)})
		}
		return table(pick(ja, "View", "画面"), rows, ja), nil
	}
	set["keys"] = func(_ map[string]string, ja bool) (string, error) {
		var rows [][2]string
		for _, k := range tui.Keys {
			rows = append(rows, [2]string{"`" + strings.Join(keyNames(k.Keys), "` `") + "`", pick(ja, k.En, k.Ja)})
		}
		return table(pick(ja, "Key", "キー"), rows, ja), nil
	}
	set["badges"] = func(map[string]string, bool) (string, error) {
		mod, err := os.ReadFile("../../go.mod")
		if err != nil {
			return "", err
		}
		m := regexp.MustCompile(`(?m)^go (\S+)$`).FindSubmatch(mod)
		if m == nil {
			return "", fmt.Errorf("go.mod has no go line")
		}
		const badge = "[![%s](https://img.shields.io/badge/%s-%s-%s?style=flat-square&logo=%s&logoColor=white)](%s)\n"
		return fmt.Sprintf(badge, "Go", "Go", m[1], "00ADD8", "go", "go.mod") +
			fmt.Sprintf(badge, "Target sbx", "sbx", sbxenv.TargetSbxVersion, "2496ED", "docker", ".github/sbx-version"), nil
	}
	set["tasks"] = tasksComponent
	return set
}

var miseTask = regexp.MustCompile(`(?m)^\[tasks\."?([a-z0-9:]+)"?\]\n(?:# ja: (.+)\n)?(?:description = "(.+)"\n)?`)

// tasksComponent lists the tasks of mise.toml, or those in only="a,b".
func tasksComponent(attrs map[string]string, ja bool) (string, error) {
	raw, err := os.ReadFile("../../mise.toml")
	if err != nil {
		return "", err
	}
	texts := map[string]string{}
	var names []string
	for _, m := range miseTask.FindAllStringSubmatch(string(raw), -1) {
		if m[2] == "" || m[3] == "" {
			return "", fmt.Errorf("task %s lacks its `# ja:` line or description", m[1])
		}
		names = append(names, m[1])
		texts[m[1]] = pick(ja, m[3], m[2])
	}
	if attrs["only"] != "" {
		names = strings.Split(attrs["only"], ",")
	}
	var rows [][2]string
	for _, n := range names {
		if texts[n] == "" {
			return "", fmt.Errorf("unknown task %q", n)
		}
		rows = append(rows, [2]string{"`mise run " + n + "`", texts[n]})
	}
	return table(pick(ja, "Task", "タスク"), rows, ja), nil
}

var keySeparator = regexp.MustCompile(` / |, `)

// keyNames splits the keys of one help row; "/" alone is a key.
func keyNames(s string) []string { return keySeparator.Split(s, -1) }

// expandReadme replaces what stands between each directive comment and its
// end with the component's current output.
func expandReadme(text string, set map[string]component, ja bool) (string, error) {
	var out []string
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		inner, isComment := strings.CutPrefix(lines[i], "<!-- ")
		drawn, ok, err := expandDirective(strings.TrimSuffix(inner, " -->"), set, ja)
		if err != nil {
			return "", err
		}
		if !isComment || !ok {
			continue
		}
		end := slices.Index(lines[i:], directiveEnd)
		if end < 0 {
			return "", fmt.Errorf("%s has no %s", lines[i], directiveEnd)
		}
		out = append(out, "", strings.TrimSuffix(drawn, "\n"), "", directiveEnd)
		i += end
	}
	return strings.Join(out, "\n"), nil
}

func TestDocumentsShowWhatTheCodeDraws(t *testing.T) {
	t.Parallel()
	for topic := range examples {
		if !slices.Contains(commandNames(), topic) {
			t.Errorf("examples for %q, which is not a command", topic)
		}
	}
	for _, file := range []string{"../../README.md", "../../README.ja.md", "../../AGENTS.md", "../../DESIGN.md"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text, err := expandReadme(string(raw), readmeComponents(t), !strings.HasSuffix(file, "README.md"))
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(file), err)
			continue
		}
		// A deleted directive would leave its last output behind as text.
		for name := range readmeComponents(t) {
			if strings.Contains(file, "README") && !strings.Contains(text, "<!-- ::"+name) && name != "guides" && name != "command-names" {
				t.Errorf("%s does not embed ::%s", filepath.Base(file), name)
			}
		}
		for topic := range examples {
			if strings.Contains(file, "README") && !regexp.MustCompile(`::examples\{command="[a-z,-]*\b`+topic+`\b`).MatchString(text) {
				t.Errorf("%s does not embed the examples of %s", filepath.Base(file), topic)
			}
		}
		golden(t, file, string(raw), text)
	}
}

func TestDirectives(t *testing.T) {
	t.Parallel()
	got, err := expandGuide("a\n::flags{command=\"disk\"}\n```\n::flags\n```\nb")
	if err != nil || !strings.Contains(got, "| `--snapshot FILE` |") || !strings.HasSuffix(got, "```\n::flags\n```\nb") {
		t.Errorf("%v\n%s", err, got)
	}
	for _, bad := range []string{"::flagz", `::flags{command="dsik"}`, "::flags{command=disk}"} {
		if out, err := expandGuide(bad + "\n"); err == nil {
			t.Errorf("%s was accepted: %s", bad, out)
		}
	}
	if _, err := expandReadme("<!-- ::flags -->\nx\n", components, false); err == nil {
		t.Error("a directive without its end was accepted")
	}
	files, _ := filepath.Glob("skills/*.md")
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := expandGuide(string(raw)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// Rules every command follows, so that a new one is consistent from its
// declaration on.
func TestContractRules(t *testing.T) {
	t.Parallel()
	verbs := []string{"list", "get", "diagnose"}
	described := map[string]flagSpec{}
	for _, c := range commands {
		for _, s := range c.Subcommands {
			if !slices.Contains(verbs, s.Name) {
				t.Errorf("%s: %q is not one of the verbs %v", s.Usage, s.Name, verbs)
			}
		}
		for _, leaf := range leavesOf(c) {
			if c.Name == "help" {
				continue
			}
			for _, want := range []string{"--json", "--help", "-h"} {
				if _, ok := findFlag(leaf.Flags, want); !ok {
					t.Errorf("%s does not take %s", leaf.Usage, want)
				}
			}
			for _, f := range leaf.Flags {
				if top, ok := findFlag(flags, f.Name); ok && top.Type != f.Type {
					t.Errorf("%s: %s is a %s here and a %s at the top level", leaf.Usage, f.Name, f.Type, top.Type)
				}
				if other, ok := described[f.Name]; ok && other.Type != f.Type {
					t.Errorf("%s: %s has two types", leaf.Usage, f.Name)
				}
				described[f.Name] = f
			}
		}
		if prose[c.Name].intro == "" {
			t.Errorf("help %s has no introduction", c.Name)
		}
	}
}

// The help panel and the READMEs list the same keys; both must match the
// keys the TUI handles.
func TestKeysMatchTheTUI(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../internal/render/tui/tui.go")
	if err != nil {
		t.Fatal(err)
	}
	handled := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s+case ("[^\n]*"):`).FindAllStringSubmatch(string(raw), -1) {
		for _, k := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
			handled[k[1]] = true
		}
	}
	explained := map[string]bool{}
	for _, row := range tui.Keys {
		for _, k := range keyNames(row.Keys) {
			k = strings.NewReplacer("↑", "up", "↓", "down").Replace(strings.ToLower(k))
			explained[k] = true
			if !handled[k] {
				t.Errorf("the help explains %q, which the TUI does not handle", k)
			}
		}
	}
	// Second ways to press an explained key.
	for _, k := range []string{"tab", "shift+tab", "left", "right", ".", ",", "pgdown", "pgup", "ctrl+d", "ctrl+u", "ctrl+c", "backspace"} {
		explained[k] = true
	}
	for k := range handled {
		if !explained[k] {
			t.Errorf("the TUI handles %q, which the help does not explain", k)
		}
	}
}

func TestHelpMatchesItsGolden(t *testing.T) {
	t.Parallel()
	for _, name := range commandNames() {
		file := filepath.Join("testdata", "help", name+".txt")
		raw, err := os.ReadFile(file)
		if err != nil && !updateGenerated {
			t.Fatal(err)
		}
		golden(t, file, string(raw), helpText(name))
	}
}

// golden compares a file with its generated text, or rewrites it.
//
//declscope:shared // screens_test.go keeps the images with it
func golden(t *testing.T, file, have, want string) {
	t.Helper()
	switch {
	case have == want:
	case updateGenerated:
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("rewrote %s", file)
	default:
		a, b := strings.Split(have, "\n"), strings.Split(want, "\n")
		i := 0
		for i < len(a) && i < len(b) && a[i] == b[i] {
			i++
		}
		a, b = append(a, "(end of file)"), append(b, "(end of file)")
		t.Errorf("%s is out of date from line %d; run `mise run generate`\n have: %s\n want: %s", filepath.Base(file), i+1, a[i], b[i])
	}
}

// Every declared flag is described in both languages and read by some
// command. Reading an undeclared one panics in parsedFlags.
func TestContractIsComplete(t *testing.T) {
	t.Parallel()
	source := ""
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if raw, err := os.ReadFile(f); err == nil && !strings.HasSuffix(f, "_test.go") {
			source += string(raw)
		}
	}
	check := func(where string, list []flagSpec) {
		seen := map[string]bool{}
		for _, f := range list {
			if f.Description == "" || f.Ja == "" || seen[f.Name] || (f.Type != "boolean" && f.Type != "string") {
				t.Errorf("%s: %s is declared twice or incompletely: %+v", where, f.Name, f)
			}
			if f.Type == "string" && f.Value == "" {
				t.Errorf("%s: %s lacks the placeholder of its value", where, f.Name)
			}
			seen[f.Name] = true
			if f.AliasOf == "" && !regexp.MustCompile(`\.(on|last|all)\("`+f.Name+`"\)`).MatchString(source) {
				t.Errorf("%s: %s is declared but never read", where, f.Name)
			}
		}
	}
	check("sbxray", flags)
	for _, c := range leafCommands() {
		if c.Description == "" || c.Ja == "" {
			t.Errorf("%s lacks a description", c.Usage)
		}
		check(c.Usage, c.Flags)
	}
}

// Prose and examples are written by hand, so every sbxray command line in
// them is checked against the contract.
func TestDocumentsMentionOnlyWhatExists(t *testing.T) {
	t.Parallel()
	files := []string{"../../README.md", "../../README.ja.md", "../../DESIGN.md", "../../AGENTS.md", "../../skills/sbxray/SKILL.md"}
	for _, pattern := range []string{"skills/*.md", "testdata/help/*.txt"} {
		more, _ := filepath.Glob(pattern)
		files = append(files, more...)
	}
	checked := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			for _, words := range commandLines(line) {
				checked++
				if err := checkCommandLine(words); err != nil {
					t.Errorf("%s:%d: %v in %q", filepath.Base(file), i+1, err, line)
				}
			}
		}
	}
	if checked < 50 {
		t.Errorf("found only %d command lines; the extraction is broken", checked)
	}
	for _, stale := range []string{"sbxray memory diagnose --snapshot x", "sbxray --jsno", "sbxray memory check", "sbxray skills get nope", "sbxray help dsik"} {
		if err := checkCommandLine(commandLines(stale)[0]); err == nil {
			t.Errorf("%q passed the check", stale)
		}
	}
}

var commandLine = regexp.MustCompile("(?:^|[\\s`'(])sbxray((?: +[^\\s`'|#>;)]+)+)")

// commandLines finds the sbxray invocations in a line, without the name.
func commandLines(line string) [][]string {
	var out [][]string
	for _, m := range commandLine.FindAllStringSubmatch(line, -1) {
		out = append(out, strings.Fields(m[1]))
	}
	return out
}

func checkCommandLine(words []string) error {
	list := flags
	if i := slices.IndexFunc(commands, func(c commandSpec) bool { return c.Name == words[0] }); i >= 0 {
		c := commands[i]
		list = c.Flags
		if len(words) > 1 && regexp.MustCompile(`^[a-z-]+$`).MatchString(words[1]) && !strings.HasPrefix(words[1], "-") {
			switch {
			case len(c.Subcommands) > 0:
				j := slices.IndexFunc(c.Subcommands, func(s commandSpec) bool { return s.Name == words[1] })
				if j < 0 {
					return fmt.Errorf("unknown subcommand %q", words[1])
				}
				list = c.Subcommands[j].Flags
				if c.Name == "skills" && words[1] == "get" && len(words) > 2 && !strings.HasPrefix(words[2], "<") &&
					!slices.ContainsFunc(builtinSkills, func(s builtinSkill) bool { return s.name == words[2] }) {
					return fmt.Errorf("unknown guide %q", words[2])
				}
			case !slices.Contains(commandNames(), words[1]):
				return fmt.Errorf("unknown command %q", words[1])
			}
		} else if len(c.Subcommands) > 0 {
			list = c.Subcommands[0].Flags
		}
	}
	for _, w := range words {
		if w == "--" {
			break
		}
		name, _, _ := strings.Cut(strings.Trim(w, "[]`.,"), "=")
		if _, ok := findFlag(list, name); strings.HasPrefix(name, "--") && !ok {
			return fmt.Errorf("unknown flag %q", name)
		}
	}
	return nil
}
