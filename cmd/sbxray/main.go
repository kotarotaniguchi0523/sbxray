// Command sbxray visualizes layered Docker Sandboxes environment files.
//
// It accepts the same paths and flags as `sbx env create`, resolves them
// offline, and shows the result as a TUI (TTY), text (--text, or non-TTY), or
// JSON (--json).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/kotarotaniguchi0523/sbxray/internal/live"
	"github.com/kotarotaniguchi0523/sbxray/internal/loader"
	"github.com/kotarotaniguchi0523/sbxray/internal/memory"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/jsonout"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/model"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/text"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/tui"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

// version is set with -ldflags "-X main.version=..." at release time.
//
//declscope:shared // describe reports the release version.
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], env{
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr,
		getenv: os.Getenv, getwd: os.Getwd, home: os.UserHomeDir, sbx: live.ExecRunner{},
		host: memory.ReadHost, now: time.Now,
		isTTY: func() bool {
			return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
		},
	}))
}

//declscope:shared // memory.go and disk.go run their commands in the same environment
type env struct {
	// stdin feeds the TUI and a disk snapshot.
	stdin          io.Reader
	stdout, stderr io.Writer
	getwd          func() (string, error)
	// sbx runs read-only sbx commands for live data.
	sbx live.Runner
	// host reads the host's memory state; now is the clock.
	host func() memory.Host
	now  func() time.Time
	// getenv reads TERM, and what tells a sandbox and its caches.
	getenv func(string) string
	// home is the home directory, read through homeDirs.
	//
	//declscope:private
	home func() (string, error)
	// isTTY decides whether the TUI starts.
	//
	//declscope:private
	isTTY func() bool
}

type options struct {
	paths        []string
	envArgs      []string
	envArgsFiles []string
	kitArgs      []string
	kitArgsFiles []string
	name         string
	clone        *bool
	skipHost     bool
	cloud        bool
	ttl          string
	onTimeout    string
	text, json   bool
	redact       bool
	failOn       string
	live         bool
	offline      bool
	help         bool
	version      bool
}

func parseArgs(args []string) (*options, error) {
	p, bad := parseFlags(flags, args, "sbxray skills get core --full")
	if bad != nil {
		return nil, bad
	}
	o := &options{
		paths:   p.args,
		envArgs: p.all("--env-arg"), envArgsFiles: p.all("--env-args-file"),
		kitArgs: p.all("--kit-arg"), kitArgsFiles: p.all("--kit-args-file"),
		skipHost: p.on("--skip-host-commands"), cloud: p.on("--cloud"),
		text: p.on("--text"), json: p.on("--json"), redact: p.on("--redact"),
		live: p.on("--live"), offline: p.on("--offline"),
		help: p.on("--help"), version: p.on("--version"),
		failOn: "none",
	}
	o.name, _ = p.last("--name")
	o.ttl, _ = p.last("--ttl")
	o.onTimeout, _ = p.last("--on-timeout")
	if level, ok := p.last("--fail-on"); ok {
		o.failOn = level
	}
	if _, ok := p.last("--clone"); ok {
		clone := p.on("--clone")
		o.clone = &clone
	}
	switch o.failOn {
	case "none", "warning", "error":
	default:
		if sbxenv.Severity(o.failOn).Rank() == 0 {
			return nil, problem("invalid_value", "--fail-on must be one of "+strings.Join(failOnValues, ", "), "sbxray skills get core --full", o.failOn, failOnValues)
		}
	}
	if o.text && o.json {
		return nil, errors.New("--text and --json cannot be combined")
	}
	if o.live && o.offline {
		return nil, errors.New("--live and --offline cannot be combined")
	}
	return o, nil
}

func run(args []string, e env) int {
	if len(args) > 0 {
		switch args[0] {
		case "describe":
			return runDescribe(args[1:], e.stdout, e.stderr)
		case "help":
			return runHelp(args[1:], e.stdout, e.stderr)
		case "skills":
			return runSkills(args[1:], e.stdout, e.stderr)
		case "memory":
			return runMemory(args[1:], e)
		case "disk":
			return runDisk(args[1:], e)
		}
	}
	o, err := parseArgs(args)
	if err != nil {
		detail, ok := err.(*cliError)
		if !ok {
			detail = problem("usage", err.Error(), "sbxray skills get core --full", "", nil)
		}
		return report(e.stderr, wantsJSON(flags, args), detail)
	}
	if o.help {
		fmt.Fprint(e.stdout, helpText("help"))
		return exitOK
	}
	if o.version {
		fmt.Fprintf(e.stdout, "sbxray %s (IR schema %s, targets sbx %s)\n", version, sbxenv.SchemaVersion, sbxenv.TargetSbxVersion)
		return exitOK
	}
	wd, err := e.getwd()
	if err != nil {
		return report(e.stderr, o.json, problem("resolve", "cannot determine the working directory", "sbxray skills get core --full", "", nil))
	}
	home, homeAliases := homeDirs(e)
	atHome := func(s string) string { return sbxenv.ShortenHome(s, home, homeAliases...) }
	shorten := func(s string) string { return model.EscapeControl(atHome(s)) }
	mode := "text"
	switch {
	case o.json:
		mode = "json"
	case o.text:
		mode = "text"
	case e.isTTY() && e.getenv("TERM") != "dumb":
		mode = "tui"
	}
	redaction := sbxenv.RedactHome
	if o.json || o.redact {
		redaction = sbxenv.RedactStrict
	}
	resolve := planResolver(o, home, homeAliases, redaction)
	// Without paths in a terminal, discover sandboxes and files and let the
	// person switch between them.
	if len(o.paths) == 0 && mode == "tui" && !o.offline {
		targets, snap := live.Discover(context.Background(), live.DiscoverRequest{
			WorkDir: wd, Runner: e.sbx, Show: shorten, Redaction: redaction,
			Resolve: func(g live.Group) (*sbxenv.Plan, error) {
				p, err := resolve(loader.Request{Paths: g.Paths, EnvArgsFiles: o.envArgsFiles, KitArgsFiles: o.kitArgsFiles, WorkDir: g.Dir, HomeDir: home})
				if err != nil {
					// As for explicit paths: the error names the file with
					// $HOME shortened, never the home directory itself.
					return nil, errors.New(atHome(err.Error()))
				}
				return p, nil
			},
		})
		if len(targets) > 0 {
			line, err := tui.RunTargets(targets, snap.Reason(redaction, shorten), e.stdin, e.stdout)
			if err != nil {
				fmt.Fprintf(e.stderr, "sbxray: %s\n", shorten(err.Error()))
				return exitUsage
			}
			fmt.Fprintln(e.stdout, line)
			worst := exitOK
			for _, t := range targets {
				if t.Plan != nil {
					worst = max(worst, threshold(o.failOn, t.Plan, t.Comparison))
				}
			}
			return worst
		}
		// Nothing found: fall through to the usual message about files.
	}

	plan, err := resolve(loader.Request{Paths: o.paths, EnvArgsFiles: o.envArgsFiles, KitArgsFiles: o.kitArgsFiles, WorkDir: wd, HomeDir: home})
	if err != nil {
		return report(e.stderr, o.json, problem("resolve", shorten(err.Error()), "sbxray skills get core --full", "", nil))
	}
	var target *live.Target
	if o.live {
		target = liveTarget(plan, e.sbx, shorten)
	}
	switch {
	case mode == "tui" && target != nil:
		var line string
		line, err = tui.RunTargets([]live.Target{*target}, target.Err, e.stdin, e.stdout)
		if err == nil {
			fmt.Fprintln(e.stdout, line)
		}
	case mode == "json" && target != nil:
		err = writeJSONWithLive(e.stdout, plan, target)
	case mode == "json":
		err = jsonout.Write(e.stdout, plan)
	case mode == "tui":
		var line string
		line, err = tui.Run(plan, e.stdin, e.stdout)
		if err == nil {
			fmt.Fprintln(e.stdout, line)
		}
	default:
		err = text.Write(e.stdout, plan)
		if err == nil && target != nil {
			err = text.WriteLive(e.stdout, target)
		}
	}
	if err != nil {
		return report(e.stderr, o.json, problem("output", shorten(err.Error()), "sbxray skills get core --full", "", nil))
	}
	var cmp *live.Comparison
	if target != nil {
		cmp = target.Comparison
	}
	return threshold(o.failOn, plan, cmp)
}

// threshold decides the exit code. warning and error count diagnostics
// only. The risk levels use the scale of the Risk view: diagnostics, items
// rated above info, and drift found by --live. Coverage gaps are premises
// of every analysis, not findings, so they never trip the threshold.
func threshold(failOn string, p *sbxenv.Plan, cmp *live.Comparison) int {
	if want := sbxenv.Severity(failOn); want.Rank() > 0 {
		worst := 0
		for _, r := range model.RiskList(p) {
			if r.Kind != model.KindCoverage {
				worst = max(worst, r.Severity.Rank())
			}
		}
		if cmp != nil {
			for _, d := range cmp.Drifts {
				worst = max(worst, d.Severity.Rank())
			}
		}
		if worst >= want.Rank() {
			return exitThreshold
		}
		return exitOK
	}
	switch failOn {
	case "error":
		if p.Summary.Errors > 0 {
			return exitThreshold
		}
	case "warning":
		if p.Summary.Errors > 0 || p.Summary.Warnings > 0 {
			return exitThreshold
		}
	}
	return exitOK
}

// liveTarget pairs one resolved plan with the sandbox it created. Err
// carries the reason when sbx gave no answer or no sandbox matches.
func liveTarget(plan *sbxenv.Plan, r live.Runner, show live.Paths) *live.Target {
	snap := live.CollectMatched(context.Background(), r, plan.Declared)
	t := &live.Target{Name: "（宣言）", State: "宣言", Plan: plan, Err: snap.Reason(plan.Meta.Redaction, show)}
	if plan.Declared != nil && plan.Declared.Name != "" {
		for _, it := range plan.Items {
			if it.ID == "name" {
				t.Name = it.Value
				break
			}
		}
	}
	if !snap.Available {
		return t
	}
	t.State = "宣言のみ（未作成）"
	if len(snap.Sandboxes) > 0 {
		sb := snap.Sandboxes[0]
		cmp := live.Compare(plan, &sb, &snap, show)
		if plan.Declared == nil || sb.Name != plan.Declared.Name {
			// sbx's name, paired by workspace; under strict redaction it
			// is hidden like every value sbx reports.
			t.Name = sb.Name
			if plan.Meta.Redaction.Strict() {
				t.Name = "<redacted>-1"
			}
		}
		t.State, t.Sandbox, t.Comparison = live.ShownState(sb.Status, plan.Meta.Redaction), &sb, &cmp
	}
	return t
}

func writeJSONWithLive(w io.Writer, plan *sbxenv.Plan, t *live.Target) error {
	var buf bytes.Buffer
	if err := jsonout.Write(&buf, plan); err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		return err
	}
	l := map[string]any{"state": t.State}
	if t.Err != "" {
		l["problem"] = t.Err
	}
	if t.Sandbox != nil {
		l["sandbox"] = t.Name
	}
	if c := t.Comparison; c != nil {
		drifts := []map[string]any{}
		for _, d := range c.Drifts {
			drifts = append(drifts, map[string]any{"kind": d.Kind, "title": d.Title, "declared": d.Declared, "actual": d.Actual,
				"fix": d.Fix, "severity": d.Severity, "itemId": d.ItemID, "source": d.Source})
		}
		l["drift"], l["checked"], l["skipped"] = drifts, c.Checked, c.Skipped
	}
	doc["live"] = l
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	// As jsonout does: <redacted> and -> stay as written, not \u003c...
	enc.SetEscapeHTML(false)
	return enc.Encode(doc)
}

// homeDirs is the home directory and, when it is a symbolic link, the
// directory it resolves to, so both are shortened to ~.
//
//declscope:shared // memory.go shortens and resolves paths the same way run does; disk.go finds caches under it
func homeDirs(e env) (string, []string) {
	home, _ := e.home()
	var aliases []string
	if home != "" {
		if resolved, err := filepath.EvalSymlinks(home); err == nil && resolved != home {
			aliases = append(aliases, resolved)
		}
	}
	return home, aliases
}

// planResolver resolves environment files into a plan with the options
// given on the command line; nil means none were given.
//
//declscope:shared // memory.go resolves the files it diagnoses the same way run does
func planResolver(o *options, home string, homeAliases []string, redaction sbxenv.Redaction) func(loader.Request) (*sbxenv.Plan, error) {
	if o == nil {
		o = &options{}
	}
	return func(req loader.Request) (*sbxenv.Plan, error) {
		// Errors name a file the way the plan does: by its name only under
		// strict redaction, else with $HOME shortened before it is quoted.
		req.Show = func(s string) string { return sbxenv.ShortenHome(s, home, homeAliases...) }
		if redaction.Strict() {
			req.Show = sbxenv.RedactFile
		}
		res, err := loader.Load(req)
		if err != nil {
			return nil, err
		}
		return sbxenv.Resolve(res.Layers, sbxenv.ResolveOptions{
			ProjectDir: res.ProjectDir, HomeDir: home, HomeAliases: homeAliases,
			EnvArgsFiles: res.EnvArgsFiles, EnvArgs: o.envArgs,
			KitArgsFiles: res.KitArgsFiles, KitArgs: o.kitArgs,
			Name: o.name, Clone: o.clone, SkipHostCommands: o.skipHost,
			Cloud: o.cloud, TTL: o.ttl, OnTimeout: o.onTimeout,
			Kits: loader.FSKits{}, Redaction: redaction,
		})
	}
}
