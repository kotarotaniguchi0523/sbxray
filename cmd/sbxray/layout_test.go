package main

// The generated help and documents must also look right: aligned columns,
// lines that fit a terminal, and tables every Markdown renderer accepts.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestHelpLayout(t *testing.T) {
	t.Parallel()
	for _, name := range commandNames() {
		for _, problem := range helpProblems(helpText(name)) {
			t.Errorf("help %s: %s", name, problem)
		}
	}
}

func TestHelpLayoutCheckCatchesBrokenHelp(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"too wide":       "Usage: x\n" + strings.Repeat("x", 81) + "\n",
		"trailing space": "Usage: x \n",
		"tab":            "Usage: x\n\ty\n",
		"wide character": "Usage: 端末\n",
		"no final line":  "Usage: x",
		"blank lines":    "Usage: x\n\n\ny\n",
		"format error":   "Usage: %!s(MISSING)\n",
		"misaligned":     "Usage: x\n\nFlags:\n  --a  one\n  --bb   two\n",
	} {
		if len(helpProblems(text)) == 0 {
			t.Errorf("%s: not detected", name)
		}
	}
}

func helpProblems(text string) []string {
	var out []string
	if !strings.HasPrefix(text, "Usage: ") || !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
		out = append(out, "does not start with the usage and end with one newline")
	}
	if strings.Contains(text, "\n\n\n") {
		out = append(out, "two blank lines in a row")
	}
	if strings.Contains(text, "%!") {
		out = append(out, "a formatting error")
	}
	column, inTable := 0, false
	for _, line := range strings.Split(text, "\n") {
		if len(line) > helpWidth {
			out = append(out, "wider than 80 columns: "+line)
		}
		if strings.TrimRight(line, " ") != line {
			out = append(out, "trailing space: "+line)
		}
		if strings.ContainsFunc(line, func(r rune) bool { return r < ' ' || r > '~' }) {
			out = append(out, "not plain ASCII: "+line)
		}
		switch {
		case strings.HasSuffix(line, ":") && !strings.HasPrefix(line, " "):
			// Prose sections such as the examples have no second column.
			title := strings.TrimSuffix(line, ":")
			column, inTable = 0, title == "Commands" || title == "Guides" || strings.HasSuffix(strings.ToLower(title), "flags")
		case line == "":
			inTable = false
		case inTable:
			at := textColumn(line)
			if column == 0 {
				column = at
			}
			if at != 0 && at != column {
				out = append(out, "misaligned: "+line)
			}
		}
	}
	return out
}

var labelAndText = regexp.MustCompile(`^  \S.*?  +`)

// textColumn is where the second column of a help row starts, or 0 when the
// row has only a label.
func textColumn(line string) int {
	if strings.HasPrefix(line, "   ") {
		return len(line) - len(strings.TrimLeft(line, " "))
	}
	return len(labelAndText.FindString(line))
}

func TestMarkdownLayout(t *testing.T) {
	t.Parallel()
	files := []string{"../../README.md", "../../README.ja.md", "../../DESIGN.md", "../../AGENTS.md", "../../skills/sbxray/SKILL.md"}
	guides, _ := filepath.Glob("skills/*.md")
	for _, file := range append(files, guides...) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// A guide is laid out as `sbxray skills get` prints it.
		text, err := expandGuide(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range markdownProblems(text) {
			t.Errorf("%s: %s", filepath.Base(file), problem)
		}
	}
}

func TestMarkdownLayoutCheckCatchesBrokenMarkdown(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"extra cell":        "| a | b |\n|---|---|\n| `x|y` | z |\n",
		"no separator":      "text\n\n| a | b |\n| c | d |\n",
		"no blank before":   "text\n| a | b |\n|---|---|\n",
		"open fence":        "```sh\nx\n",
		"open code":         "| a | b |\n|---|---|\n| `x | z |\n",
		"unpaired mark":     "<!-- ::flags -->\n\nx\n",
		"mark beside table": "<!-- ::flags -->\n| a | b |\n|---|---|\n<!-- ::end -->\n",
	} {
		if len(markdownProblems(text)) == 0 {
			t.Errorf("%s: not detected", name)
		}
	}
}

var (
	separatorRow = regexp.MustCompile(`^\|(:?-+:?\|)+$`)
	markLine     = regexp.MustCompile(`^<!-- ::(end)?`)
)

func markdownProblems(text string) []string {
	var out []string
	fence, open := false, false
	lines := strings.Split(text, "\n")
	cells := 0
	for i, line := range lines {
		previous := ""
		if i > 0 {
			previous = lines[i-1]
		}
		if strings.HasPrefix(strings.TrimLeft(line, " "), "```") {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		if m := markLine.FindStringSubmatch(line); m != nil {
			end := m[1] == "end"
			if open != end {
				out = append(out, "unpaired mark: "+line)
			}
			open = !end
			if end && previous != "" || !end && i+1 < len(lines) && lines[i+1] != "" {
				out = append(out, "a mark needs a blank line inside the block: "+line)
			}
		}
		if !strings.HasPrefix(line, "|") {
			cells = 0
			continue
		}
		n := strings.Count(strings.ReplaceAll(line, `\|`, ""), "|") - 1
		if cells == 0 {
			cells = n
			if previous != "" {
				out = append(out, "no blank line before the table: "+line)
			}
			if i+1 >= len(lines) || !separatorRow.MatchString(lines[i+1]) {
				out = append(out, "a table without its separator row: "+line)
			}
		}
		if n != cells {
			out = append(out, "a row with a different number of cells: "+line)
		}
		if strings.Count(line, "`")%2 != 0 {
			out = append(out, "an unclosed code span: "+line)
		}
	}
	if fence {
		out = append(out, "an unclosed code fence")
	}
	if open {
		out = append(out, "an unclosed generated block")
	}
	return out
}
