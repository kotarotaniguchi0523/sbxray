package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/kotarotaniguchi0523/sbxray/internal/live"
)

// Documents embed components, each drawn by the code that owns the
// information. A directive is a line of its own:
//
//	::flags{command="disk"}
//
// The guides in skills/ keep only the directives, and `sbxray skills get`
// replaces them when it prints a guide, so a guide cannot fall behind its
// binary. GitHub shows the READMEs as they are, so there the directive is a
// comment above its last output, which `mise run generate` replaces.

//declscope:shared(test) // docs_test.go adds the components only the READMEs use
type component func(attrs map[string]string, ja bool) (string, error)

//declscope:shared(test) // docs_test.go expands the READMEs with them
var components = map[string]component{
	"flags":      flagsComponent,
	"commands":   commandsComponent,
	"exit-codes": exitCodesComponent,
	"examples":   examplesComponent,
	"sbx-commands": func(_ map[string]string, ja bool) (string, error) {
		var rows [][2]string
		for _, c := range live.Commands {
			rows = append(rows, [2]string{"`sbx " + strings.Join(c.Args, " ") + "`", pick(ja, c.En, c.Ja)})
		}
		return table(pick(ja, "Command", "コマンド"), rows, ja), nil
	},
	"guides": func(map[string]string, bool) (string, error) {
		out := ""
		for _, s := range builtinSkills {
			out += "- `sbxray skills get " + s.name + "`: " + s.description() + "\n"
		}
		return out, nil
	},
	"command-names": func(map[string]string, bool) (string, error) {
		return "Use `--` before a path if a filename matches a command (`" + strings.Join(commandNames(), "`, `") + "`).\n", nil
	},
}

// flagsComponent is the table of a command's flags. Without a command it is
// that of the top-level flags, under their headings when grouped="true".
func flagsComponent(attrs map[string]string, ja bool) (string, error) {
	if name := attrs["command"]; name != "" {
		i := slices.IndexFunc(commands, func(c commandSpec) bool { return c.Name == name })
		if i < 0 {
			return "", fmt.Errorf("unknown command %q", name)
		}
		var list []flagSpec
		for _, c := range leavesOf(commands[i]) {
			list = append(list, c.Flags...)
		}
		return flagTable(list, ja), nil
	}
	if attrs["grouped"] != "true" {
		return flagTable(flags, ja), nil
	}
	var parts []string
	for _, g := range flagGroups {
		list := slices.DeleteFunc(slices.Clone(flags), func(f flagSpec) bool { return f.Group != g })
		parts = append(parts, "### "+g+"\n\n"+flagTable(list, ja))
	}
	return strings.Join(parts, "\n"), nil
}

func flagTable(list []flagSpec, ja bool) string {
	var rows [][2]string
	for _, f := range list {
		if f.AliasOf == "" {
			rows = append(rows, [2]string{"`" + flagLabel(list, f) + "`", flagText(f, ja)})
		}
	}
	return table(pick(ja, "Flag", "フラグ"), rows, ja)
}

func commandsComponent(_ map[string]string, ja bool) (string, error) {
	var rows [][2]string
	for _, c := range leafCommands() {
		rows = append(rows, [2]string{"`" + c.Usage + "`", pick(ja, c.Description, c.Ja)})
	}
	return table(pick(ja, "Command", "コマンド"), rows, ja), nil
}

func exitCodesComponent(_ map[string]string, ja bool) (string, error) {
	text := exitText([]int{exitOK, exitThreshold, exitUsage}, ja)
	return pick(ja, "Exit codes: "+text+".\n", "終了コード: "+text+"。\n"), nil
}

//declscope:shared(test) // docs_test.go draws the tables of the TUI with it
func table(first string, rows [][2]string, ja bool) string {
	out := "| " + first + " | " + pick(ja, "Description", "説明") + " |\n|---|---|\n"
	for _, r := range rows {
		out += "| " + strings.ReplaceAll(r[0], "|", `\|`) + " | " + strings.ReplaceAll(r[1], "|", `\|`) + " |\n"
	}
	return out
}

//declscope:shared // examples.go and docs_test.go choose the language of their components with it
func pick(ja bool, en, japanese string) string {
	if ja {
		return japanese
	}
	return en
}

var (
	directive = regexp.MustCompile(`^::([a-z-]+)(?:\{([^{}]*)\})?$`)
	attribute = regexp.MustCompile(`^([a-z]+)="([^"]*)"$`)
)

// expandDirective draws the component a directive line names. ok is false
// for any other line.
//
//declscope:shared(test) // docs_test.go expands the directives of the READMEs with it
func expandDirective(line string, set map[string]component, ja bool) (out string, ok bool, err error) {
	m := directive.FindStringSubmatch(line)
	if m == nil {
		return "", false, nil
	}
	draw, known := set[m[1]]
	if !known {
		return "", true, fmt.Errorf("unknown component %q", line)
	}
	attrs := map[string]string{}
	for _, field := range strings.Fields(m[2]) {
		a := attribute.FindStringSubmatch(field)
		if a == nil {
			return "", true, fmt.Errorf("malformed attribute %q in %q", field, line)
		}
		attrs[a[1]] = a[2]
	}
	out, err = draw(attrs, ja)
	return out, true, err
}

// expandGuide replaces the directives of a guide, except inside code fences.
//
//declscope:shared // skills.go prints guides through it
func expandGuide(text string) (string, error) {
	var b strings.Builder
	fence := false
	for line := range strings.Lines(text) {
		bare := strings.TrimSuffix(line, "\n")
		if strings.HasPrefix(bare, "```") {
			fence = !fence
		}
		if !fence {
			out, ok, err := expandDirective(bare, components, false)
			if err != nil {
				return "", err
			}
			if ok {
				b.WriteString(out)
				continue
			}
		}
		b.WriteString(line)
	}
	return b.String(), nil
}
