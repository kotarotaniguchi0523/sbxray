package main

// The documents repeat parts of the command-line contract. Those parts are
// generated from it: `mise run generate` (UPDATE_GENERATED=1) rewrites
// them, and without it these tests fail when a document is out of date.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var updateGenerated = os.Getenv("UPDATE_GENERATED") == "1"

// documents lists the files with generated blocks and the blocks each must
// have.
var documents = map[string][]string{
	"../../README.md":     {"commands", "flags", "exit-codes"},
	"../../README.ja.md":  {"commands", "flags", "exit-codes"},
	"skills/core.md":      {"exit-codes", "guides"},
	"skills/core_full.md": {"command-names", "flags"},
	"skills/memory.md":    {"memory-flags"},
	"skills/disk.md":      {"disk-flags"},
}

// block is the current text of a generated block.
func block(file, name string) string {
	ja := strings.HasSuffix(file, ".ja.md")
	head := func(first string) string {
		if ja {
			return "| " + map[string]string{"Flag": "フラグ", "Command": "コマンド"}[first] + " | 説明 |\n|---|---|\n"
		}
		return "| " + first + " | Description |\n|---|---|\n"
	}
	table := func(list []flagSpec) string {
		out := head("Flag")
		for _, f := range list {
			if f.AliasOf == "" {
				out += row(flagLabel(list, f), flagText(f, ja))
			}
		}
		return out
	}
	switch name {
	case "commands":
		out := head("Command")
		for _, c := range leafCommands() {
			text := c.Description
			if ja {
				text = c.Ja
			}
			out += row(c.Usage, text)
		}
		return out
	case "flags":
		if strings.HasPrefix(file, "../") {
			return table(flags)
		}
		var parts []string
		for _, g := range flagGroups {
			list := slices.DeleteFunc(slices.Clone(flags), func(f flagSpec) bool { return f.Group != g })
			parts = append(parts, "### "+g+"\n\n"+table(list))
		}
		return strings.Join(parts, "\n")
	case "exit-codes":
		codes := []int{exitOK, exitThreshold, exitUsage}
		if ja {
			return "終了コード: " + exitText(codes, true) + "。\n"
		}
		return "Exit codes: " + exitText(codes, false) + ".\n"
	case "guides":
		out := ""
		for _, s := range builtinSkills {
			out += "- `sbxray skills get " + s.name + "`: " + s.description() + "\n"
		}
		return out
	case "command-names":
		return "Use `--` before a path if a filename matches a command (`" + strings.Join(commandNames(), "`, `") + "`).\n"
	case "memory-flags":
		return table(memoryFlags)
	case "disk-flags":
		return table(diskFlags)
	}
	panic("unknown block " + name)
}

func row(code, text string) string {
	return "| `" + strings.ReplaceAll(code, "|", `\|`) + "` | " + strings.ReplaceAll(text, "|", `\|`) + " |\n"
}

var generatedBlock = regexp.MustCompile(`(?s)(<!-- BEGIN GENERATED ([a-z-]+)[^\n]*-->\n)(.*?)(<!-- END GENERATED -->\n)`)

func TestGeneratedDocuments(t *testing.T) {
	t.Parallel()
	for file, want := range documents {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var have []string
		text := generatedBlock.ReplaceAllStringFunc(string(raw), func(s string) string {
			m := generatedBlock.FindStringSubmatch(s)
			have = append(have, m[2])
			if !slices.Contains(want, m[2]) {
				t.Errorf("%s has an unexpected generated block %q", file, m[2])
				return s
			}
			return m[1] + "\n" + block(file, m[2]) + "\n" + m[4]
		})
		slices.Sort(have)
		if expected := slices.Sorted(slices.Values(want)); !slices.Equal(have, expected) {
			t.Errorf("%s has the generated blocks %v, want %v", file, have, expected)
			continue
		}
		golden(t, file, string(raw), text)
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
