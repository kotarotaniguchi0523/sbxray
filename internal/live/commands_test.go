package live_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kotarotaniguchi0523/sbxray/internal/live"
)

// With no sbx on PATH an allowed command fails with ErrNoSbx, and a refused
// one fails before sbx is even looked up.
func TestExecRunnerRunsOnlyTheAllowlist(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	run := func(line string) error {
		_, err := live.ExecRunner{}.Run(context.Background(), strings.Fields(line)...)
		return err
	}
	for _, line := range []string{"ls --json", "policy ls x --json", "secret ls --sandbox x --json", "mcp ls --json"} {
		if err := run(line); !errors.Is(err, live.ErrNoSbx) {
			t.Errorf("sbx %s: %v", line, err)
		}
	}
	for _, line := range []string{"", "--json", "ls", "stop x --json", "rm x --json", "policy allow network x --json", "secret set x --json", "exec x ls --json", "--debug ls --json"} {
		if err := run(line); err == nil || errors.Is(err, live.ErrNoSbx) {
			t.Errorf("sbx %s was not refused: %v", line, err)
		}
	}
	for _, c := range live.Commands {
		if c.En == "" || c.Ja == "" || c.Args[len(c.Args)-1] != "ls" {
			t.Errorf("%v: only described listing commands belong here", c.Args)
		}
	}
}
