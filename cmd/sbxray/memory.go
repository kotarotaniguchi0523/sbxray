package main

import (
	"context"
	"fmt"

	"github.com/kotarotaniguchi0523/sbxray/internal/live"
	"github.com/kotarotaniguchi0523/sbxray/internal/loader"
	"github.com/kotarotaniguchi0523/sbxray/internal/memory"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/model"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/text"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

//declscope:shared // contract.go publishes them
var memoryFlags = append([]flagSpec{
	boolean("--text", "Emit plain text (default)", "テキストで出力（既定）"),
	boolean("--json", "Emit JSON (strictly redacted)", "JSON で出力（値を厳しく伏せる）"),
	boolean("--redact", "Apply strict redaction to text", "テキストでも値を厳しく伏せる"),
	boolean("--live", "Read sandboxes with 'sbx ls --json --no-input' (read-only)", "`sbx ls --json --no-input` で sandbox を読む（読み取り専用）"),
	boolean("--offline", "Never run sbx (default)", "`sbx` を実行しない（既定）"),
}, helpFlags...)

//declscope:shared // main.go dispatches `sbxray memory ...` here.
func runMemory(args []string, e env) int {
	jsonMode := wantsJSON(memoryFlags, args)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(e.stdout, helpText("memory"))
		return exitOK
	}
	if args[0] != "diagnose" {
		return report(e.stderr, jsonMode, problem("unknown_command", fmt.Sprintf("unknown memory command %q", args[0]), "sbxray help memory", args[0], []string{"diagnose"}))
	}
	p, bad := parseFlags(memoryFlags, args[1:], "sbxray help memory")
	if bad != nil {
		return report(e.stderr, jsonMode, bad)
	}
	if p.on("--help") {
		fmt.Fprint(e.stdout, helpText("memory"))
		return exitOK
	}
	if len(p.args) > 0 {
		return report(e.stderr, jsonMode, problem("usage", "memory diagnose takes no paths; it reads the working directory and, with --live, the workspaces of existing sandboxes", "sbxray help memory", "", nil))
	}
	asJSON, redact, liveMode := p.on("--json"), p.on("--redact"), p.on("--live")
	if p.on("--text") && asJSON {
		return report(e.stderr, jsonMode, problem("usage", "--text and --json cannot be combined", "sbxray help memory", "", nil))
	}
	if liveMode && p.on("--offline") {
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
