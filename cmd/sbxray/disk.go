package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/kotarotaniguchi0523/sbxray/internal/disk"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/text"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

//declscope:shared // main.go prints this for `sbxray help disk`.
const diskUsage = `Usage: sbxray disk diagnose [--text|--json] [--snapshot FILE|-]

Diagnose how full a sandbox's own root filesystem is, read-only. Its size is
fixed when the sandbox is created, so it can run out while the host has
plenty of space. Inside a sandbox the guest's disks are measured with statfs;
elsewhere they are unknown unless --snapshot gives values taken in the guest.
Disks shared from the host are listed apart and never judged. Regenerable
caches are suggested for cleanup. Nothing is deleted, stopped, or changed,
and sbx is never run.

Flags:
  --text           Emit plain text (default)
  --json           Emit JSON (no paths; can be read back with --snapshot)
  --snapshot FILE  Read values taken in a guest instead of measuring ('-' for
                   stdin): the --json output of this command, or the output of
                   df -PkT and df -PiT run with LC_ALL=C
  -h, --help       Show this help

Examples:
  sbxray disk diagnose
  sbx exec <sandbox-name> sh -c 'export LC_ALL=C; df -PkT / /var/lib/docker; df -PiT / /var/lib/docker' > df.txt
  sbxray disk diagnose --snapshot df.txt

Run sbx exec yourself; it starts the sandbox if it is stopped.
Exit codes: 0 ok (whatever the diagnosis), 2 usage error or unreadable snapshot.
`

//declscope:shared // describe.go publishes them in the contract
var diskFlags = []flagSpec{
	{"--text", "boolean", false, false, nil, "Emit plain text (default)"},
	{"--json", "boolean", false, false, nil, "Emit JSON without paths"},
	{"--snapshot", "string", false, nil, nil, "Read values taken in a guest from a file, or stdin with '-'"},
	{"--help", "boolean", false, false, nil, "Show usage"},
	{"-h", "boolean", false, false, nil, "Show usage"},
}

//declscope:shared // main.go dispatches `sbxray disk ...` here.
func runDisk(args []string, e env) int {
	jsonMode := wantsJSON(args)
	fail := func(message string) int {
		return report(e.stderr, jsonMode, problem("usage", message, "sbxray help disk", "", nil))
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(e.stdout, diskUsage)
		return exitOK
	}
	if args[0] != "diagnose" {
		return report(e.stderr, jsonMode, problem("unknown_command", fmt.Sprintf("unknown disk command %q", args[0]), "sbxray help disk", args[0], []string{"diagnose"}))
	}
	var asText, asJSON, hasSnapshot bool
	var snapshot string
	for i := 1; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		switch name {
		case "-h", "--help":
			fmt.Fprint(e.stdout, diskUsage)
			return exitOK
		case "--snapshot":
			if !hasVal {
				if i++; i < len(args) {
					val = args[i]
				}
			}
			if val == "" {
				return fail("flag --snapshot needs a file or -")
			}
			snapshot, hasSnapshot = val, true
			continue
		case "--text", "--json":
		default:
			if !strings.HasPrefix(a, "-") {
				return fail("disk diagnose takes no paths; pass a snapshot with --snapshot FILE")
			}
			return report(e.stderr, jsonMode, problem("unknown_flag", "unknown flag "+name, "sbxray help disk", name, flagNames(diskFlags)))
		}
		on := true
		if hasVal {
			switch strings.ToLower(val) {
			case "true", "1":
			case "false", "0":
				on = false
			default:
				return fail("flag " + name + " expects true or false")
			}
		}
		if name == "--text" {
			asText = on
		} else {
			asJSON = on
		}
	}
	if asText && asJSON {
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
