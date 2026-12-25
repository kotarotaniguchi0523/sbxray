package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// Help is generated from the contract; only the prose is written here. It
// fits an 80-column terminal.

const (
	//declscope:shared(test) // layout_test.go holds every line to it
	helpWidth = 80
	// labelWidth is the widest label that shares a line with its text.
	labelWidth = 27
)

type helpProse struct {
	// intro follows the usage lines; outro ends the help.
	//
	//declscope:shared(test) // docs_test.go checks it
	intro string
	outro string
	// exits are the exit codes the command can return.
	exits []int
}

//declscope:shared(test) // docs_test.go wants an introduction for every command
var prose = map[string]helpProse{
	"help": {
		intro: `Statically resolves Docker Sandboxes environment files (sbxenv*.yaml) and local
kits (./kits/*) offline, showing effective config, provenance, boundaries,
diagnostics, and optional read-only drift against running sandboxes.

Examples:
  sbxray                             Interactive TUI (finds files & sandboxes)
  sbxray --json                      Structured, strictly redacted JSON output
  sbxray base.sbxenv.yaml local.sbxenv.yaml --env-arg workspace=./app
  sbxray . --text --fail-on=warning  CI gate (exit 1 on warnings or errors)
  sbxray . --json --live             Include read-only live sandbox drift
`,
		outro: `For coding agents:
  Always use --json (preferred) or --text instead of the interactive TUI.
  Run 'sbxray skills get core' (or 'sbxray skills list') to read version-matched
  instructions directly from this binary without searching the web.

Pass '--' before a path if a filename matches a command ('sbxray -- help').
`,
		exits: []int{exitOK, exitThreshold, exitUsage},
	},
	"describe": {
		intro: "Print the CLI contract, or one command of it, as JSON.\n",
		exits: []int{exitOK, exitUsage},
	},
	"skills": {
		intro: "Print version-matched documentation and agent workflows embedded in this binary.\n",
		exits: []int{exitOK, exitUsage},
	},
	"memory": {
		intro: `Diagnose memory pressure across sandboxes, read-only. Three things are kept
apart: the host's physical memory, swap, and memory pressure (read through
sysctl on macOS only), each sandbox's memory limit (sandboxOptions.memory in
its environment file), and the memory used inside each sandbox, which sbx's
listings do not report and is shown as unknown. With --live it suggests
sandboxes to stop and, separately, stopped sandboxes to clean up for disk.
Nothing is stopped, removed, or changed.
`,
		outro: "The diagnosis itself never changes the exit code.\n",
		exits: []int{exitOK, exitUsage},
	},
	"disk": {
		intro: `Diagnose how full a sandbox's own root filesystem is, read-only. Its size is
fixed when the sandbox is created, so it can run out while the host has
plenty of space. Inside a sandbox the guest's disks are measured with statfs;
elsewhere they are unknown unless --snapshot gives values taken in the guest.
Disks shared from the host are listed apart and never judged. Regenerable
caches are suggested for cleanup. Nothing is deleted, stopped, or changed,
and sbx is never run.
`,
		outro: `A snapshot is the --json output of this command, or the output of df -PkT and
df -PiT run in the guest with LC_ALL=C.

Examples:
  sbxray disk diagnose
  sbx exec <sandbox-name> sh -c 'export LC_ALL=C
    df -PkT / /var/lib/docker; df -PiT / /var/lib/docker' > df.txt
  sbxray disk diagnose --snapshot df.txt

Run sbx exec yourself; it starts the sandbox if it is stopped.
The diagnosis itself never changes the exit code.
`,
		exits: []int{exitOK, exitUsage},
	},
}

// helpText is the help of one command, or of sbxray itself for "help".
//
//declscope:shared // every command prints its help with it
func helpText(topic string) string {
	b := &strings.Builder{}
	p := prose[topic]
	if topic == "help" {
		b.WriteString("Usage: sbxray [PATH...] [flags]\n       sbxray <command> [args]\n\n" + p.intro)
		var rows []helpRow
		for _, c := range leafCommands() {
			rows = append(rows, helpRow{strings.TrimPrefix(c.Usage, "sbxray "), c.Description})
		}
		helpSection(b, "Commands", rows)
		for _, g := range flagGroups {
			var list []flagSpec
			for _, f := range flags {
				if f.Group == g {
					list = append(list, f)
				}
			}
			helpSection(b, g, flagRows(list))
		}
	} else {
		c := commands[slices.IndexFunc(commands, func(c commandSpec) bool { return c.Name == topic })]
		leaves := leavesOf(c)
		for i, l := range leaves {
			b.WriteString([]string{"Usage: ", "       "}[min(i, 1)] + l.Usage + "\n")
		}
		b.WriteString("\n" + p.intro)
		if topic == "skills" {
			var rows []helpRow
			for _, s := range builtinSkills {
				rows = append(rows, helpRow{"skills get " + s.name, s.description()})
			}
			helpSection(b, "Guides", rows)
		}
		var list []flagSpec
		for _, l := range leaves {
			for _, f := range l.Flags {
				if _, ok := findFlag(list, f.Name); !ok && f.Name != "--help" && f.AliasOf == "" {
					list = append(list, f)
				}
			}
		}
		helpSection(b, "Flags", flagRows(append(list, helpFlags...)))
	}
	b.WriteString("\n" + p.outro)
	b.WriteString("Exit codes: " + exitText(p.exits, false) + ".\n")
	return b.String()
}

// leafCommands are the commands a person can run, without the parents that
// only group them.
//
//declscope:shared // components.go: the documents list the same commands
func leafCommands() []commandSpec {
	var out []commandSpec
	for _, c := range commands {
		out = append(out, leavesOf(c)...)
	}
	return out
}

//declscope:shared // components.go gathers the flags of a command with it
func leavesOf(c commandSpec) []commandSpec {
	if len(c.Subcommands) > 0 {
		return c.Subcommands
	}
	return []commandSpec{c}
}

type helpRow struct{ label, text string }

func flagRows(list []flagSpec) []helpRow {
	var rows []helpRow
	for _, f := range list {
		if f.AliasOf == "" {
			rows = append(rows, helpRow{flagLabel(list, f), flagText(f, false)})
		}
	}
	return rows
}

// flagLabel is a flag with its short form and the value it takes.
//
//declscope:shared // components.go: the documents label flags the same way
func flagLabel(list []flagSpec, f flagSpec) string {
	label := f.Name
	for _, a := range list {
		if a.AliasOf == f.Name {
			label = a.Name + ", " + label
		}
	}
	switch {
	case f.Value != "":
		label += " " + f.Value
	case f.Type == "boolean" && f.Default == nil:
		// Not given differs from false.
		label += "[=true|false]"
	}
	return label
}

// flagText is a flag's description with what the contract knows about it.
//
//declscope:shared // components.go: the documents describe flags the same way
func flagText(f flagSpec, ja bool) string {
	text, or, repeat, byDefault, open, end := f.Description, ": ", "repeatable", "default ", " (", ")"
	if ja {
		text, repeat, byDefault, open, end = f.Ja, "複数指定可", "既定は ", "（", "）"
	}
	if len(f.Values) > 0 {
		text += or + strings.Join(f.Values, ", ")
	}
	if f.Repeatable {
		text += open + repeat + end
	}
	if s, ok := f.Default.(string); ok {
		text += open + byDefault + s + end
	}
	return text
}

//declscope:shared // components.go: the documents explain the exit codes in the same words
func exitText(codes []int, ja bool) string {
	var parts []string
	for _, e := range exitCodes {
		if !slices.Contains(codes, e.code) {
			continue
		}
		if ja {
			parts = append(parts, fmt.Sprintf("`%d` %s", e.code, e.ja))
		} else {
			parts = append(parts, fmt.Sprintf("%d %s", e.code, e.en))
		}
	}
	return strings.Join(parts, map[bool]string{false: ", ", true: "、"}[ja])
}

// helpSection prints rows as two columns, wrapping the second.
func helpSection(b *strings.Builder, title string, rows []helpRow) {
	fmt.Fprintf(b, "\n%s:\n", title)
	width := 0
	for _, r := range rows {
		if len(r.label) <= labelWidth {
			width = max(width, len(r.label))
		}
	}
	indent := strings.Repeat(" ", width+4)
	for _, r := range rows {
		line := fmt.Sprintf("  %-*s  ", width, r.label)
		if len(r.label) > width {
			fmt.Fprintf(b, "  %s\n", r.label)
			line = indent
		}
		start := len(line)
		for _, word := range strings.Fields(r.text) {
			if len(line) > start && len(line)+1+len(word) > helpWidth {
				b.WriteString(line + "\n")
				line = indent
				start = len(line)
			}
			if len(line) > start {
				line += " "
			}
			line += word
		}
		b.WriteString(line + "\n")
	}
}

// runHelp prints the help of one command, or of sbxray itself.
//
//declscope:shared // main.go dispatches `sbxray help` here
func runHelp(args []string, stdout, stderr io.Writer) int {
	jsonMode := wantsJSON(flags, args)
	topic := "help"
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			topic = a
			break
		}
	}
	if !slices.Contains(commandNames(), topic) {
		return report(stderr, jsonMode, problem("unknown_command", fmt.Sprintf("unknown command %q", topic), "sbxray help", topic, commandNames()))
	}
	fmt.Fprint(stdout, helpText(topic))
	return exitOK
}
