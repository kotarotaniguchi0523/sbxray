package disk

import (
	"slices"
	"testing"

	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

const (
	mib = uint64(1) << 20
	gib = uint64(1) << 30
)

// percentUsed is a filesystem of 100 units with n used.
func percentUsed(n, unit uint64) *Amount { return newAmount(100*unit, n*unit, (100-n)*unit) }

func guest(list ...Filesystem) Report {
	return Diagnose(Snapshot{Source: "guest", Filesystems: list})
}

func severityOf(r Report, kind string) sbxenv.Severity {
	for _, f := range r.Findings {
		if f.Kind == kind {
			return f.Severity
		}
	}
	return ""
}

func TestDiagnoseThresholds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		used           uint64
		status         string
		space, inodesS sbxenv.Severity
	}{
		{0, "ok", "", ""}, {84, "ok", "", ""},
		{85, "medium", sbxenv.SeverityMedium, sbxenv.SeverityMedium},
		{94, "medium", sbxenv.SeverityMedium, sbxenv.SeverityMedium},
		{95, "high", sbxenv.SeverityHigh, sbxenv.SeverityHigh},
		{100, "high", sbxenv.SeverityHigh, sbxenv.SeverityHigh},
	} {
		// Large units keep the 1 GiB floor out of the way below 100%.
		space := guest(Filesystem{Kind: GuestRoot, Bytes: percentUsed(tc.used, gib)})
		if got := severityOf(space, "guest-root-space"); space.Status != tc.status || got != tc.space {
			t.Errorf("space %d%%: status %s, severity %q", tc.used, space.Status, got)
		}
		inodes := guest(Filesystem{Kind: GuestRoot, Bytes: percentUsed(10, gib), Inodes: percentUsed(tc.used, 1000)})
		if got := severityOf(inodes, "guest-root-inodes"); inodes.Status != tc.status || got != tc.inodesS {
			t.Errorf("inodes %d%%: status %s, severity %q", tc.used, inodes.Status, got)
		}
	}
}

func TestNewAmountRoundsThePercentageUpLikeDf(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		total, used, available uint64
		want                   int
	}{
		{10000, 8400, 1600, 84}, {10000, 8401, 1599, 85}, {10000, 9400, 600, 94}, {10000, 9401, 599, 95},
		{10000, 1, 9999, 1}, {10000, 0, 10000, 0},
		// Reserved space counts neither as used nor as available.
		{10000, 9000, 500, 95}, {10000, 9500, 0, 100},
	} {
		if a := newAmount(tc.total, tc.used, tc.available); a == nil || a.UsedPercent != tc.want {
			t.Errorf("newAmount(%d, %d, %d) = %+v, want %d%%", tc.total, tc.used, tc.available, a, tc.want)
		}
	}
	for _, bad := range [][3]uint64{{0, 0, 0}, {10, 11, 0}, {10, 5, 6}, {10, 0, 0}, {1<<57 + 1, 1, 1}, {1 << 63, 1 << 62, 1 << 62}, {10, 5, ^uint64(0)}} {
		if a := newAmount(bad[0], bad[1], bad[2]); a != nil {
			t.Errorf("newAmount(%v) = %+v, want unknown", bad, a)
		}
	}
}

func TestDiagnoseRootFullWhileTheHostHasRoom(t *testing.T) {
	t.Parallel()
	// The reported case: 440 MiB left of about 20 GiB, 98%, on a host with
	// hundreds of GiB free.
	r := guest(
		Filesystem{Kind: HostShared, Bytes: newAmount(1000*gib, 500*gib, 500*gib)},
		Filesystem{Kind: GuestRoot, Bytes: newAmount(20*gib, 20*gib-440*mib, 440*mib)},
	)

	if r.Status != "high" || severityOf(r, "guest-root-space") != sbxenv.SeverityHigh {
		t.Fatalf("status %s, findings %+v", r.Status, r.Findings)
	}
	if root := r.Filesystems[0]; root.Kind != GuestRoot || root.Bytes.UsedPercent != 98 {
		t.Errorf("root = %+v", root)
	}
	if want := "使用率 98%、空き 440 MiB（全体 20.0 GiB）。"; r.Findings[0].Evidence != want {
		t.Errorf("evidence = %q, want %q", r.Findings[0].Evidence, want)
	}
}

func TestDiagnoseLowRootFloor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		available uint64
		want      string
	}{{gib - 1, "high"}, {gib, "ok"}} {
		if r := guest(Filesystem{Kind: GuestRoot, Bytes: newAmount(4*gib, 3*gib, tc.available)}); r.Status != tc.want {
			t.Errorf("%d bytes available: status %s, want %s", tc.available, r.Status, tc.want)
		}
	}
	// The floor is for the root only.
	if r := guest(Filesystem{Kind: GuestDocker, Bytes: newAmount(gib, gib/2, gib/2)}); len(r.Findings) != 0 {
		t.Errorf("findings = %+v", r.Findings)
	}
}

func TestDiagnoseNeverJudgesTheHost(t *testing.T) {
	t.Parallel()
	r := guest(
		Filesystem{Kind: HostShared, Bytes: percentUsed(100, gib), Inodes: percentUsed(100, 10)},
		Filesystem{Kind: HostShared, Bytes: percentUsed(100, gib)},
	)

	if len(r.Findings) != 0 || r.Status != "unknown" {
		t.Errorf("status %s, findings %+v", r.Status, r.Findings)
	}
	hosts := 0
	for _, f := range r.Filesystems {
		if f.Kind == HostShared {
			hosts++
		}
	}
	if hosts != 1 {
		t.Errorf("one host disk shared twice made %d rows", hosts)
	}
}

func TestDiagnoseKeepsUnknownUnknown(t *testing.T) {
	t.Parallel()
	r := Diagnose(Snapshot{Source: "none", Problem: "x"})
	if r.Status != "unknown" || len(r.Findings) != 0 || r.MeasuredAt != nil || len(r.Candidates) != 0 {
		t.Errorf("report = %+v", r)
	}
	for _, f := range r.Filesystems {
		if f.Bytes != nil || f.Inodes != nil {
			t.Errorf("made up a value: %+v", f)
		}
	}
	// Known inodes that are running out still warn.
	if r := guest(Filesystem{Kind: GuestRoot, Inodes: percentUsed(99, 10)}); r.Status != "high" {
		t.Errorf("status = %s", r.Status)
	}
	// Healthy inodes do not vouch for the space.
	if r := guest(Filesystem{Kind: GuestRoot, Inodes: percentUsed(1, 10)}); r.Status != "unknown" {
		t.Errorf("status = %s", r.Status)
	}
	// A full Docker disk is reported without changing the root's status.
	if r := guest(Filesystem{Kind: GuestRoot, Bytes: percentUsed(10, gib)}, Filesystem{Kind: GuestDocker, Bytes: percentUsed(99, gib)}); r.Status != "ok" || severityOf(r, "guest-docker-space") != sbxenv.SeverityHigh {
		t.Errorf("status %s, findings %+v", r.Status, r.Findings)
	}
}

func TestDiagnoseCandidates(t *testing.T) {
	t.Parallel()
	n := func(v uint64) *uint64 { return &v }
	r := Diagnose(Snapshot{Source: "guest", Caches: []CacheSize{
		{ID: "apt"}, {ID: "npm", Bytes: n(smallCache - 1)}, {ID: "pip", Bytes: n(smallCache)}, {ID: "go-build", Bytes: n(gib), Partial: true}, {ID: "database", Bytes: n(9 * gib)},
	}})

	var ids []string
	for _, c := range r.Candidates {
		ids = append(ids, c.ID)
	}
	if want := []string{"go-build", "pip", "apt"}; !slices.Equal(ids, want) {
		t.Fatalf("candidates = %v, want %v", ids, want)
	}
	if !r.Candidates[0].Partial || r.Candidates[2].Bytes != nil {
		t.Errorf("candidates = %+v", r.Candidates)
	}
}
