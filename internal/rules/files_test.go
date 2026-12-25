package rules_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const root = "../.."

// tracked are the files in the git index, so staged new ones too.
//
//declscope:shared // code_test.go picks the Go files from it
func tracked(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skipf("not a git checkout: %v", err) // a source archive, or the Nix sandbox
	}
	return slices.DeleteFunc(strings.Split(string(out), "\x00"), func(f string) bool {
		info, err := os.Lstat(filepath.Join(root, f))
		return f == "" || err != nil || !info.Mode().IsRegular()
	})
}

//declscope:shared // code_test.go parses what it reads
func read(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

type lineRule struct {
	why string
	bad *regexp.Regexp
	// ok excuses a match; files limits the rule, nil meaning every file.
	ok, files *regexp.Regexp
	// comments are checked too when set.
	comments bool
	// catches must be found, passes must not.
	catches, passes string
}

var automation = regexp.MustCompile(`^(\.github/|tools/|nix/|mise\.toml$|hk\.pkl$|flake\.nix$|\.goreleaser)`)

var lineRules = []lineRule{
	{why: "a real home directory; write ~/… or /work/…", comments: true,
		bad:     regexp.MustCompile(`/Users/[A-Za-z0-9._-]+|/home/[A-Za-z0-9._-]+`),
		ok:      regexp.MustCompile(`^(/Users/(runner|x|me|alice)|/home/(agent|al|alice|me|tester|runner|a|ag|agen\.\.))$`),
		catches: "/Users/" + "somebody/x", passes: "/home/agent/.cache"},
	{why: "Homebrew; declare the tool in mise.toml or Nix", files: automation,
		bad: regexp.MustCompile(`(?i)\bbrew (install|bundle|tap|upgrade)\b|homebrew`), catches: "brew install jq", passes: "abbreviated"},
	{why: "`nix flake update` ignores the age of a commit; use tools/ci/flake-lock-update.sh", files: automation,
		bad: regexp.MustCompile(`nix flake update`), catches: "nix flake update", passes: "nix flake check"},
	{why: "skipping the hooks", files: automation,
		bad: regexp.MustCompile(`--no-verify`), catches: "git push --no-verify", passes: "git push"},
	{why: "an unpinned version", files: automation,
		bad: regexp.MustCompile(`@latest\b|=\s*"latest"`), catches: "go install x@latest", passes: "x@v1.2.3"},
	{why: "an action that is not pinned to a commit", files: regexp.MustCompile(`^\.github/(workflows|actions)/`),
		bad: regexp.MustCompile(`uses:\s*\S+`), ok: regexp.MustCompile(`uses:\s*(\./\S*|\S+@[0-9a-f]{40})$`),
		catches: "uses: actions/checkout@v7", passes: "uses: ./.github/actions/go-cache"},
}

func (r lineRule) find(line string) string {
	if at := strings.TrimSpace(line); !r.comments && (strings.HasPrefix(at, "#") || strings.HasPrefix(at, "//")) {
		return ""
	}
	for _, m := range r.bad.FindAllString(line, -1) {
		if r.ok == nil || !r.ok.MatchString(m) {
			return m
		}
	}
	return ""
}

func TestTrackedFilesFollowTheRules(t *testing.T) {
	t.Parallel()
	for _, r := range lineRules {
		if r.find(r.catches) == "" || r.find(r.passes) != "" {
			t.Errorf("the check for %s is broken", r.why)
		}
	}
	for _, file := range tracked(t) {
		text := read(t, file)
		if strings.Contains(text, "\x00") {
			continue
		}
		for i, line := range strings.Split(text, "\n") {
			for _, r := range lineRules {
				if r.files == nil || r.files.MatchString(file) {
					if m := r.find(line); m != "" {
						t.Errorf("%s:%d: %s: %s", file, i+1, r.why, m)
					}
				}
			}
		}
	}
}

func TestToolsArePinnedAndAged(t *testing.T) {
	t.Parallel()
	mise := read(t, "mise.toml")
	_, tools, _ := strings.Cut(mise, "\n[tools]\n")
	tools, _, _ = strings.Cut(tools, "\n[")
	exact := regexp.MustCompile(`^\S+ = "v?\d+\.\d+\.\d+"$`)
	count := 0
	for _, line := range strings.Split(tools, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		count++
		if !exact.MatchString(line) {
			t.Errorf("mise.toml: not an exact version: %s", line)
		}
	}
	if count == 0 {
		t.Error("mise.toml: found no tools")
	}
	for file, wants := range map[string][]string{
		"mise.toml":     {"\nlockfile = true\n", "\nlocked = true\n", "\nminimum_release_age = \"2d\"\n", "\npin = true\n"},
		"renovate.json": {`"minimumReleaseAge": "2 days"`, `"pinDigests": true`, `"rangeStrategy": "pin"`},
	} {
		for _, want := range wants {
			if !strings.Contains(read(t, file), want) {
				t.Errorf("%s lost the setting %s", file, strings.TrimSpace(want))
			}
		}
	}
}

var (
	drawnBlock = regexp.MustCompile(`(?s)<!-- ::[a-z].*?<!-- ::end -->`)
	// A table row that starts with a flag or a command.
	copiedRow = regexp.MustCompile("(?m)^\\| *`(?:-|sbxray |sbx |mise run ).*$")
	imagePath = regexp.MustCompile(`docs/images/[A-Za-z0-9._-]+`)
	version   = regexp.MustCompile(`v0\.\d+\.\d+`)
	repoPath  = regexp.MustCompile("`((?:cmd|internal|pkg|tools|docs|e2e|testdata|nix|skills|\\.github)/[^`\\s]*)`")
	taskName  = regexp.MustCompile(`mise run ([a-z0-9:]+)`)
)

// copyProblems finds what a document should embed instead of writing out.
func copyProblems(text string) []string {
	text = drawnBlock.ReplaceAllString(text, "")
	var out []string
	for _, row := range copiedRow.FindAllString(text, -1) {
		out = append(out, "a hand-written table of flags or commands; embed a component: "+row)
	}
	for _, m := range imagePath.FindAllString(text, -1) {
		out = append(out, "an image the code did not draw; embed ::screen: "+m)
	}
	for _, m := range version.FindAllString(text, -1) {
		out = append(out, "a version that will go stale; embed ::badges: "+m)
	}
	return out
}

func TestDocumentsEmbedInsteadOfCopying(t *testing.T) {
	t.Parallel()
	files := tracked(t)
	documents := slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		return !regexp.MustCompile(`^(README(\.ja)?|DESIGN|AGENTS)\.md$|^skills/|^cmd/sbxray/skills/`).MatchString(f)
	})
	all := ""
	for _, file := range documents {
		text := read(t, file)
		all += text
		for _, problem := range copyProblems(text) {
			t.Errorf("%s: %s", file, problem)
		}
		for _, m := range repoPath.FindAllStringSubmatch(text, -1) {
			if found, _ := filepath.Glob(filepath.Join(root, m[1])); len(found) == 0 {
				t.Errorf("%s mentions %s, which does not exist", file, m[1])
			}
		}
		for _, m := range taskName.FindAllStringSubmatch(text, -1) {
			if mise := read(t, "mise.toml"); !strings.Contains(mise, "[tasks."+m[1]+"]") && !strings.Contains(mise, `[tasks."`+m[1]+`"]`) {
				t.Errorf("%s mentions the task %s, which mise.toml does not have", file, m[1])
			}
		}
	}
	for _, file := range files {
		if strings.HasPrefix(file, "docs/images/") && !strings.Contains(all, file) {
			t.Errorf("%s: no component draws it", file)
		}
	}
	if en, ja := directives(read(t, "README.md")), directives(read(t, "README.ja.md")); !slices.Equal(en, ja) {
		t.Errorf("the READMEs embed different components:\n en %v\n ja %v", en, ja)
	}
	for _, bad := range []string{"| `--json` | x |", "![x](docs/images/x.png)", "needs sbx v0.54.0"} {
		if len(copyProblems(bad)) == 0 {
			t.Errorf("%s: not detected", bad)
		}
	}
	if p := copyProblems("<!-- ::flags -->\n| `--json` | x |\n<!-- ::end -->"); len(p) > 0 {
		t.Errorf("a drawn table was reported: %v", p)
	}
}

func directives(text string) []string {
	return regexp.MustCompile(`(?m)^<!-- ::.*$`).FindAllString(text, -1)
}
