package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/kotarotaniguchi0523/sbxray/internal/disk"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/text"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

//declscope:shared // contract.go publishes them
var diskFlags = append([]flagSpec{
	boolean("--text", "Emit plain text (default)", "テキストで出力（既定）"),
	boolean("--json", "Emit JSON (no paths; --snapshot can read it back)", "JSON で出力（パスを含まず、`--snapshot` で読み直せる）"),
	{Name: "--snapshot", Type: "string", Value: "FILE", Description: "Read values taken in a guest instead of measuring ('-' for stdin)", Ja: "測る代わりに、ゲストで取った値を読む（`-` は標準入力）"},
}, helpFlags...)

//declscope:shared // main.go dispatches `sbxray disk ...` here.
func runDisk(args []string, e env) int {
	jsonMode := wantsJSON(diskFlags, args)
	fail := func(message string) int {
		return report(e.stderr, jsonMode, problem("usage", message, "sbxray help disk", "", nil))
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(e.stdout, helpText("disk"))
		return exitOK
	}
	if args[0] != "diagnose" {
		return report(e.stderr, jsonMode, problem("unknown_command", fmt.Sprintf("unknown disk command %q", args[0]), "sbxray help disk", args[0], []string{"diagnose"}))
	}
	p, bad := parseFlags(diskFlags, args[1:], "sbxray help disk")
	if bad != nil {
		return report(e.stderr, jsonMode, bad)
	}
	if p.on("--help") {
		fmt.Fprint(e.stdout, helpText("disk"))
		return exitOK
	}
	if len(p.args) > 0 {
		return fail("disk diagnose takes no paths; pass a snapshot with --snapshot FILE")
	}
	asJSON := p.on("--json")
	snapshot, hasSnapshot := p.last("--snapshot")
	if hasSnapshot && snapshot == "" {
		return fail("flag --snapshot needs a file or -")
	}
	if p.on("--text") && asJSON {
		return fail("--text and --json cannot be combined")
	}
	var s disk.Snapshot
	if hasSnapshot {
		b, err := readSnapshot(snapshot, e.stdin)
		if err == nil {
			s, err = disk.ParseSnapshot(b)
		}
		if err != nil {
			return report(e.stderr, jsonMode, problem("snapshot", err.Error(), "sbxray help disk", "", nil))
		}
	} else {
		home, _ := homeDirs(e)
		s = disk.Measure(disk.Where{Now: e.now(), Getenv: e.getenv, Home: home})
	}
	r := disk.Diagnose(s)
	if asJSON {
		return writeJSON(e.stdout, e.stderr, true, struct {
			SchemaVersion string           `json:"schemaVersion"`
			Kind          string           `json:"kind"`
			Redaction     sbxenv.Redaction `json:"redaction"`
			disk.Report
		}{"1", "disk-diagnosis", sbxenv.RedactStrict, r})
	}
	if err := text.WriteDisk(e.stdout, r); err != nil {
		return report(e.stderr, false, problem("output", err.Error(), "sbxray help disk", "", nil))
	}
	return exitOK
}

// readSnapshot reads a regular file, or stdin for "-". Its errors never
// carry the path.
func readSnapshot(name string, stdin io.Reader) ([]byte, error) {
	in := stdin
	if name != "-" {
		// Checked before opening: opening a named pipe would block.
		if info, err := os.Stat(name); err != nil {
			return nil, errors.New("cannot read the snapshot file")
		} else if !info.Mode().IsRegular() {
			return nil, errors.New("the snapshot is not a regular file")
		}
		f, err := os.Open(name)
		if err != nil {
			return nil, errors.New("cannot read the snapshot file")
		}
		defer f.Close()
		in = f
	}
	b, err := io.ReadAll(io.LimitReader(in, disk.MaxSnapshot+1))
	if err != nil {
		return nil, errors.New("cannot read the snapshot")
	}
	if len(b) > disk.MaxSnapshot {
		return nil, errors.New("the snapshot is larger than 1 MiB")
	}
	return b, nil
}
