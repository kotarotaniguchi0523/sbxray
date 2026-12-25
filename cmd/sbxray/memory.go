package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/kotarotaniguchi0523/sbxray/internal/live"
	"github.com/kotarotaniguchi0523/sbxray/internal/loader"
	"github.com/kotarotaniguchi0523/sbxray/internal/memory"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/model"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/text"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

//declscope:shared // main.go prints this for `sbxray help memory`.
const memoryUsage = `Usage: sbxray memory diagnose [--text|--json] [--live|--offline] [--redact]

Diagnose memory pressure across sandboxes, read-only. Three things are kept
apart: the host's physical memory, swap, and memory pressure (read through
sysctl on macOS only), each sandbox's memory limit (sandboxOptions.memory in
its environment file), and the memory used inside each sandbox, which sbx's
listings do not report and is shown as unknown. With --live it suggests
sandboxes to stop and, separately, stopped sandboxes to clean up for disk.
Nothing is stopped, removed, or changed.

Flags:
  --text      Emit plain text (default)
  --json      Emit JSON (strictly redacted)
  --redact    Apply strict redaction to text
  --live      Read sandboxes with 'sbx ls --json --no-input' (read-only)
  --offline   Never run sbx (default)
  -h, --help  Show this help

Exit codes: 0 ok, 2 usage error.
`

//declscope:shared // describe.go publishes them in the contract
var memoryFlags = []flagSpec{
	{"--text", "boolean", false, false, nil, "Emit plain text (default)"},
	{"--json", "boolean", false, false, nil, "Emit strictly redacted JSON"},
	{"--redact", "boolean", false, false, nil, "Apply strict redaction to text"},
	{"--live", "boolean", false, false, nil, "Read sandboxes with 'sbx ls --json --no-input' (read-only)"},
	{"--offline", "boolean", false, false, nil, "Never run sbx (default)"},
	{"--help", "boolean", false, false, nil, "Show usage"},
	{"-h", "boolean", false, false, nil, "Show usage"},
}

//declscope:shared // main.go dispatches `sbxray memory ...` here.
func runMemory(args []string, e env) int {
	jsonMode := wantsJSON(args)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(e.stdout, memoryUsage)
		return exitOK
	}
	if args[0] != "diagnose" {
		return report(e.stderr, jsonMode, problem("unknown_command", fmt.Sprintf("unknown memory command %q", args[0]), "sbxray help memory", args[0], []string{"diagnose"}))
	}
	var asText, asJSON, redact, liveMode, offline bool
	for _, a := range args[1:] {
		if a == "-h" || a == "--help" {
			fmt.Fprint(e.stdout, memoryUsage)
			return exitOK
		}
		name, val, hasVal := strings.Cut(a, "=")
		on := true
		if hasVal {
			switch strings.ToLower(val) {
			case "true", "1":
			case "false", "0":
				on = false
			default:
				return report(e.stderr, jsonMode, problem("usage", "flag "+name+" expects true or false", "sbxray help memory", "", nil))
			}
		}
		switch name {
		case "--text":
			asText = on
		case "--json":
			asJSON = on
		case "--redact":
			redact = on
		case "--live":
			liveMode = on
		case "--offline":
			offline = on
		default:
			if !strings.HasPrefix(a, "-") {
				return report(e.stderr, jsonMode, problem("usage", "memory diagnose takes no paths; it reads the working directory and, with --live, the workspaces of existing sandboxes", "sbxray help memory", "", nil))
			}
			return report(e.stderr, jsonMode, problem("unknown_flag", "unknown flag "+a, "sbxray help memory", name, flagNames(memoryFlags)))
		}
	}
	if asText && asJSON {
		return report(e.stderr, jsonMode, problem("usage", "--text and --json cannot be combined", "sbxray help memory", "", nil))
	}
	if liveMode && offline {
		return report(e.stderr, jsonMode, problem("usage", "--live and --offline cannot be combined", "sbxray help memory", "", nil))
	}
	wd, err := e.getwd()
	if err != nil {
		return report(e.stderr, jsonMode, problem("resolve", "cannot determine the working directory", "sbxray help memory", "", nil))
	}
	home, aliases := homeDirs(e)
	redaction := sbxenv.RedactHome
	if asJSON || redact {
		redaction = sbxenv.RedactStrict
	}
	resolve := planResolver(nil, home, aliases, redaction)
	req := live.DiscoverRequest{
		WorkDir: wd, Redaction: redaction, ListOnly: true,
		Show: func(s string) string { return model.EscapeControl(sbxenv.ShortenHome(s, home, aliases...)) },
		Resolve: func(g live.Group) (*sbxenv.Plan, error) {
			return resolve(loader.Request{Paths: g.Paths, WorkDir: g.Dir, HomeDir: home})
		},
	}
	if liveMode {
		req.Runner = e.sbx
	}
	targets, snap := live.Discover(context.Background(), req)

	in := memory.Input{Now: e.now(), Host: e.host(), LiveQueried: liveMode, LiveAvailable: snap.Available}
	if liveMode && !snap.Available {
		// Only sbxray's own words: sbx's error text can name paths.
		in.LiveProblem = snap.Problem
	}
	for _, t := range targets {
		in.Entries = append(in.Entries, memoryEntry(t))
	}
	r := memory.Diagnose(in)
	if asJSON {
		return writeJSON(e.stdout, e.stderr, true, struct {
			SchemaVersion string           `json:"schemaVersion"`
			Kind          string           `json:"kind"`
			Redaction     sbxenv.Redaction `json:"redaction"`
			memory.Report
		}{"1", "memory-diagnosis", redaction, r})
	}
	if err := text.WriteMemory(e.stdout, r); err != nil {
		return report(e.stderr, false, problem("output", err.Error(), "sbxray help memory", "", nil))
	}
	return exitOK
}

// memoryEntry is what the diagnosis needs from one discovered target. No
// path is carried over, and no error text, which can name one.
func memoryEntry(t live.Target) memory.Entry {
	e := memory.Entry{Name: t.Name, ParseError: t.Plan == nil && t.Sandbox == nil}
	if t.Plan != nil {
		e.Declared = true
		for _, it := range t.Plan.Items {
			if it.ID == "sandboxOptions.memory" {
				e.Memory, e.MemorySet = it.Value, true
			}
		}
	}
	if sb := t.Sandbox; sb != nil {
		e.Created, e.Status, e.LastUsedAt, e.Ports = true, sb.Status, sb.LastUsedAt, len(sb.Ports)
	}
	return e
}
