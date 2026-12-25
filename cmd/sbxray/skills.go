package main

import (
	"embed"
	"fmt"
	"io"
	"regexp"
	"strings"
)

//go:embed skills/*.md
var embeddedSkills embed.FS

//declscope:shared // usage.go lists the guides
type builtinSkill struct {
	name string
	//declscope:private
	file string
	//declscope:private
	fullFile string
}

//declscope:shared // usage.go lists the guides
var builtinSkills = []builtinSkill{
	{name: "core", file: "skills/core.md", fullFile: "skills/core_full.md"},
	{name: "ci", file: "skills/ci.md"},
	{name: "live-drift", file: "skills/live-drift.md"},
	{name: "memory", file: "skills/memory.md"},
	{name: "disk", file: "skills/disk.md"},
}

// parseSkillDoc splits optional YAML frontmatter (--- ... ---) from a skill
// markdown document and returns its description and body.
func parseSkillDoc(raw string) (description, body string) {
	if !strings.HasPrefix(raw, "---\n") {
		return "", raw
	}
	rest := raw[len("---\n"):]
	fm, after, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return "", raw
	}
	for _, line := range strings.Split(fm, "\n") {
		k, v, found := strings.Cut(line, ":")
		if found && strings.TrimSpace(k) == "description" {
			description = strings.TrimSpace(v)
		}
	}
	return description, after
}

// description is the one in the guide's frontmatter.
//
//declscope:shared // usage.go lists the guides with it
func (s builtinSkill) description() string {
	raw, err := embeddedSkills.ReadFile(s.file)
	if err != nil {
		return ""
	}
	desc, _ := parseSkillDoc(string(raw))
	return desc
}

//declscope:shared // contract.go publishes them
var skillsListFlags = append([]flagSpec{
	boolean("--json", "List the guides, or report errors, as JSON", "一覧とエラーを JSON で出力"),
}, helpFlags...)

//declscope:shared // contract.go publishes them
var skillsGetFlags = append([]flagSpec{
	boolean("--json", "Report errors as JSON", "エラーを JSON で出力"),
	boolean("--full", "Include full reference material (get only; core has it)", "全リファレンスも含める（`get` のみ。`core` にある）"),
}, helpFlags...)

// generatedMark matches the lines that delimit a generated block, each with
// the blank line inside the block. Readers of a guide do not need them.
var generatedMark = regexp.MustCompile(`<!-- BEGIN GENERATED [^\n]*-->\n\n|\n<!-- END GENERATED -->\n`)

//declscope:shared // main.go dispatches `sbxray skills ...` subcommands here.
func runSkills(args []string, stdout, stderr io.Writer) int {
	jsonMode := wantsJSON(skillsListFlags, args)
	if len(args) > 0 && args[0] == "get" {
		return runSkillsGet(args[1:], stdout, stderr, jsonMode)
	}
	p, bad := parseFlags(skillsListFlags, args, "sbxray skills --help")
	if bad != nil {
		return report(stderr, jsonMode, bad)
	}
	if p.on("--help") || len(p.args) > 0 && p.args[0] == "help" {
		fmt.Fprint(stdout, helpText("skills"))
		return exitOK
	}
	if len(p.args) > 0 && p.args[0] != "list" {
		return report(stderr, jsonMode, problem("unknown_subcommand", fmt.Sprintf("unknown subcommand %q", p.args[0]), "sbxray skills list", p.args[0], []string{"list", "get", "help"}))
	}
	if len(p.args) > 1 {
		return report(stderr, jsonMode, problem("usage", fmt.Sprintf("unexpected argument %q", p.args[1]), "sbxray skills list", p.args[1], flagNames(skillsListFlags)))
	}
	type entry struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		SupportsFull bool   `json:"supportsFull"`
	}
	var entries []entry
	if !jsonMode {
		fmt.Fprintln(stdout, "Built-in skills (run 'sbxray skills get <name>' to read):")
		fmt.Fprintln(stdout)
	}
	for _, s := range builtinSkills {
		if jsonMode {
			entries = append(entries, entry{s.name, s.description(), s.fullFile != ""})
		} else {
			fmt.Fprintf(stdout, "  %-12s %s\n", s.name, s.description())
		}
	}
	if jsonMode {
		return writeJSON(stdout, stderr, true, map[string][]entry{"skills": entries})
	}
	return exitOK
}

func runSkillsGet(args []string, stdout, stderr io.Writer, jsonMode bool) int {
	p, bad := parseFlags(skillsGetFlags, args, "sbxray skills --help")
	if bad != nil {
		return report(stderr, jsonMode, bad)
	}
	if p.on("--help") {
		fmt.Fprint(stdout, helpText("skills"))
		return exitOK
	}
	if len(p.args) == 0 {
		return report(stderr, jsonMode, problem("usage", "missing skill name", "sbxray skills list", "", nil))
	}
	if len(p.args) > 1 {
		return report(stderr, jsonMode, problem("usage", fmt.Sprintf("expected one skill name, got extra %q", p.args[1]), "sbxray skills list", "", nil))
	}
	name, full := p.args[0], p.on("--full")
	for _, s := range builtinSkills {
		if s.name != name {
			continue
		}
		raw, err := embeddedSkills.ReadFile(s.file)
		if err != nil {
			return report(stderr, jsonMode, problem("load", err.Error(), "sbxray skills list", "", nil))
		}
		_, body := parseSkillDoc(string(raw))
		fmt.Fprint(stdout, generatedMark.ReplaceAllString(body, ""))
		if full && s.fullFile != "" {
			extra, err := embeddedSkills.ReadFile(s.fullFile)
			if err != nil {
				return report(stderr, jsonMode, problem("load", err.Error(), "sbxray skills list", "", nil))
			}
			fmt.Fprintln(stdout)
			fmt.Fprint(stdout, generatedMark.ReplaceAllString(string(extra), ""))
		}
		return exitOK
	}
	var names []string
	for _, s := range builtinSkills {
		names = append(names, s.name)
	}
	return report(stderr, jsonMode, problem("unknown_skill", fmt.Sprintf("unknown skill %q", name), "sbxray skills list", name, names))
}
