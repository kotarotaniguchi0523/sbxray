package memory

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

var now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func size(n uint64) *uint64 { return &n }

func knownHost(total uint64, p Pressure, swapUsed uint64) Host {
	return Host{Source: "test", TotalBytes: size(total), Swap: &Swap{TotalBytes: 2 * gib, UsedBytes: swapUsed}, Pressure: p}
}

func running(name, memory, lastUsed string) Entry {
	return Entry{Name: name, Declared: true, Memory: memory, MemorySet: memory != "", Created: true, Status: "running", LastUsedAt: lastUsed}
}

func live(entries ...Entry) Input {
	return Input{Now: now, LiveQueried: true, LiveAvailable: true, Entries: entries}
}

func kinds(r Report) []string {
	var out []string
	for _, f := range r.Findings {
		out = append(out, f.Kind)
	}
	return out
}

func names(list []Suggestion) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.Name)
	}
	return out
}

func TestParseLimitAcceptsOnlyTheDocumentedUnits(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]uint64{"512m": 512 * mib, "8g": 8 * gib, "8G": 8 * gib, "16k": 16 << 10, "1t": 1 << 40, " 4g ": 4 * gib} {
		if got, ok := parseLimit(in); !ok || got != want {
			t.Errorf("parseLimit(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "8", "1.5g", "8gb", "8GiB", "-1g", "<redacted>", "99999999999t"} {
		if got, ok := parseLimit(in); ok {
			t.Errorf("parseLimit(%q) = %d; a form sbx does not document must not be guessed", in, got)
		}
	}
}

func TestGuestUsageIsNeverReported(t *testing.T) {
	t.Parallel()
	// Act
	r := Diagnose(live(running("a", "8g", ""), Entry{Name: "b", Created: true, Status: "stopped"}))

	// Assert
	for _, row := range r.Sandboxes {
		if row.GuestUsageBytes != nil {
			t.Errorf("%s: guest usage %d, but sbx's listings do not report it", row.Name, *row.GuestUsageBytes)
		}
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "ゲスト（sandbox の中）のメモリ使用量") {
		t.Errorf("the notes must say why guest usage is unknown: %q", r.Notes)
	}
}

func TestHostPressureAndSwapAreFindingsOfTheHost(t *testing.T) {
	t.Parallel()
	// Arrange
	in := live(running("a", "4g", ""))
	in.Host = knownHost(16*gib, PressureCritical, 1*gib)

	// Act
	r := Diagnose(in)

	// Assert
	if got := kinds(r); !slices.Equal(got, []string{"host-pressure", "host-swap"}) {
		t.Fatalf("findings = %v", got)
	}
	if r.Findings[0].Severity != sbxenv.SeverityHigh || r.Findings[0].Subject != "" {
		t.Errorf("critical pressure: %+v", r.Findings[0])
	}
	if !strings.Contains(r.StopAdvice, "圧迫の兆候があります") {
		t.Errorf("stop advice = %q", r.StopAdvice)
	}
}

func TestNormalHostWithoutSwapShowsNoPressure(t *testing.T) {
	t.Parallel()
	// Arrange
	in := live(running("a", "4g", ""))
	in.Host = knownHost(16*gib, PressureNormal, 0)

	// Act
	r := Diagnose(in)

	// Assert
	if got := kinds(r); !slices.Equal(got, []string{"no-pressure"}) {
		t.Fatalf("findings = %v", got)
	}
	if !strings.Contains(r.StopAdvice, "急いで止める必要は見当たりません") {
		t.Errorf("stop advice = %q", r.StopAdvice)
	}
}

func TestUnknownHostJudgesNothingAboutTheHost(t *testing.T) {
	t.Parallel()
	// Arrange
	in := live(running("a", "8g", ""), running("b", "", ""))
	in.Host = Host{Pressure: PressureUnknown}

	// Act
	r := Diagnose(in)

	// Assert
	if len(r.Findings) != 0 {
		t.Errorf("an unknown host must not yield findings: %v", kinds(r))
	}
	if r.Totals.RunningLimitPercent != nil {
		t.Error("no share of an unknown host")
	}
	b := r.Sandboxes[1]
	if b.Limit.Source != "unknown" || b.Limit.Bytes != nil {
		t.Errorf("the default of an unknown host must stay unknown: %+v", b.Limit)
	}
	if r.Totals.RunningLimitBytes != 8*gib || r.Totals.RunningLimitUnknown != 1 {
		t.Errorf("totals = %+v", r.Totals)
	}
}

func TestDefaultLimitFollowsTheDocumentedFormula(t *testing.T) {
	t.Parallel()
	for host, want := range map[uint64]uint64{16 * gib: 8 * gib, 128 * gib: 32 * gib, 512 * mib: 512 * mib} {
		// Arrange
		in := live(running("a", "", ""))
		in.Host = knownHost(host, PressureNormal, 0)

		// Act
		l := Diagnose(in).Sandboxes[0].Limit

		// Assert
		if l.Source != "default-estimate" || l.Bytes == nil || *l.Bytes != want {
			t.Errorf("host %s: limit %+v, want %s", FormatBytes(host), l, FormatBytes(want))
		}
	}
}

func TestLimitsAddingUpPastTheHostAreReviewedLargestFirst(t *testing.T) {
	t.Parallel()
	// Arrange
	in := live(running("a", "8g", ""), running("b", "12g", ""), Entry{Name: "c", Declared: true, Memory: "32g", MemorySet: true, Created: true, Status: "stopped"})
	in.Host = knownHost(16*gib, PressureNormal, 0)

	// Act
	r := Diagnose(in)

	// Assert
	if !slices.Contains(kinds(r), "limits-exceed-host") {
		t.Fatalf("findings = %v", kinds(r))
	}
	if p := r.Totals.RunningLimitPercent; p == nil || *p != 125 {
		t.Errorf("share = %v, want 125", p)
	}
	// c is stopped, so it adds nothing to the total, but its own limit is
	// above the host.
	if got := names(r.LimitReviews); !slices.Equal(got, []string{"c", "b", "a"}) {
		t.Errorf("limit reviews = %v", got)
	}
	if slices.Contains(kinds(r), "no-pressure") {
		t.Error("limits past the host are a sign of pressure")
	}
}

func TestEachDeclaredLimitIsCheckedAgainstTheDocumentedBounds(t *testing.T) {
	t.Parallel()
	for memory, want := range map[string]string{
		"256m": "limit-below-minimum", "13g": "limit-above-75-percent", "20g": "limit-above-host", "12g": "",
	} {
		// Arrange
		in := live(running("a", memory, ""))
		in.Host = knownHost(16*gib, PressureNormal, 0)

		// Act
		got := kinds(Diagnose(in))

		// Assert
		if want == "" && !slices.Equal(got, []string{"no-pressure"}) || want != "" && !slices.Contains(got, want) {
			t.Errorf("%s: findings %v, want %q", memory, got, want)
		}
	}
}

func TestUnreadableLimitIsUnknownAndReviewed(t *testing.T) {
	t.Parallel()
	// Act
	r := Diagnose(live(running("a", "1.5g", ""), running("b", "<redacted>", "")))

	// Assert
	for _, row := range r.Sandboxes {
		if row.Limit.Source != "unknown" || row.Limit.Bytes != nil {
			t.Errorf("%s: %+v", row.Name, row.Limit)
		}
	}
	if got := names(r.LimitReviews); !slices.Equal(got, []string{"a"}) {
		t.Errorf("only the unreadable value is reviewed, not the hidden one: %v", got)
	}
}

func TestStopCandidatesPutTheLongestUnusedFirst(t *testing.T) {
	t.Parallel()
	// Arrange
	in := live(
		running("recent", "4g", "2026-12-24T12:00:00Z"),
		running("idle", "4g", "2026-12-10T12:00:00Z"),
		running("never", "4g", ""),
		running("idle-big", "16g", "2026-12-10T12:00:00Z"),
		running("<redacted>-1", "4g", "2026-12-01T12:00:00Z"),
		Entry{Name: "stopped", Created: true, Status: "stopped"},
	)

	// Act
	r := Diagnose(in)

	// Assert
	if got := names(r.StopCandidates); !slices.Equal(got, []string{"<redacted>-1", "idle-big", "idle", "recent", "never"}) {
		t.Fatalf("stop candidates = %v", got)
	}
	if c := r.StopCandidates[0]; c.Command != "" {
		t.Errorf("a hidden name must get no command: %q", c.Command)
	}
	if c := r.StopCandidates[1]; c.Command != "sbx stop idle-big" || !slices.Contains(c.Reasons, "最終使用: 2026-12-10（15 日前）") {
		t.Errorf("idle-big = %+v", c)
	}
}

func TestDiskCandidatesAreTheStoppedSandboxes(t *testing.T) {
	t.Parallel()
	// Act
	r := Diagnose(live(
		running("up", "4g", ""),
		Entry{Name: "old", Created: true, Status: "stopped", LastUsedAt: "2026-10-01T00:00:00Z"},
		Entry{Name: "newer", Declared: true, Created: true, Status: "stopped", LastUsedAt: "2026-12-01T00:00:00Z"},
	))

	// Assert
	if got := names(r.DiskCandidates); !slices.Equal(got, []string{"old", "newer"}) {
		t.Fatalf("disk candidates = %v", got)
	}
	for _, c := range r.DiskCandidates {
		if c.Command != "" {
			t.Errorf("no removal command is suggested: %q", c.Command)
		}
	}
	if len(r.DiskCommands) == 0 || !strings.HasSuffix(r.DiskCommands[1].Command, "--dry-run") {
		t.Errorf("disk commands = %+v", r.DiskCommands)
	}
}

func TestOfflineSuggestsNothingThatNeedsSbx(t *testing.T) {
	t.Parallel()
	// Arrange
	in := Input{Now: now, Host: knownHost(16*gib, PressureCritical, 0), Entries: []Entry{{Name: "a", Declared: true, Memory: "20g", MemorySet: true}}}

	// Act
	r := Diagnose(in)

	// Assert
	if len(r.StopCandidates) != 0 || len(r.DiskCandidates) != 0 {
		t.Errorf("offline: stop %v, disk %v", names(r.StopCandidates), names(r.DiskCandidates))
	}
	if r.Sandboxes[0].State != "declared" || !slices.Contains(kinds(r), "limit-above-host") {
		t.Errorf("offline still checks the declaration: %+v %v", r.Sandboxes[0], kinds(r))
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "--live") {
		t.Error("the notes must say how to read the sandboxes")
	}
}

func TestOnlyAParsedLastUseIsShown(t *testing.T) {
	t.Parallel()
	// Act
	r := Diagnose(live(running("a", "", "<redacted> or anything"), running("b", "", "2026-12-20T09:00:00+09:00"), running("c", "", "2027-01-01T00:00:00Z")))

	// Assert
	got := map[string]string{}
	for _, row := range r.Sandboxes {
		got[row.Name] = row.LastUsedAt
	}
	if got["a"] != "" || got["b"] != "2026-12-20T00:00:00Z" || got["c"] != "" {
		t.Errorf("last used = %v; sbx's text must not be copied, and a time in the future is unknown", got)
	}
}

func TestNotRespondingSandboxIsRunningAndReported(t *testing.T) {
	t.Parallel()
	// Act
	r := Diagnose(live(Entry{Name: "stuck", Created: true, Status: "running (not responding)"}))

	// Assert
	if row := r.Sandboxes[0]; row.State != "running" || row.StateLabel != "稼働中（応答なし）" {
		t.Errorf("row = %+v", row)
	}
	if !slices.Contains(kinds(r), "not-responding") {
		t.Errorf("findings = %v", kinds(r))
	}
}
