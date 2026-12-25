// Package disk diagnoses how full a sandbox's own disks are. The guest's
// root filesystem has a fixed size of its own, so free space on the host
// says nothing about it; the two are kept apart here. The package only
// reads: it deletes nothing, stops nothing, and never reports a path.
package disk

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kotarotaniguchi0523/sbxray/internal/memory"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

// refSpace documents the root filesystem's default of 20 GB, that it is
// sized before the sandbox is created, and that the Docker data disk is
// independent of it.
const refSpace = "https://docs.docker.com/ai/sandboxes/troubleshooting/#sandbox-runs-out-of-disk-space"

// The thresholds are sbxray's own; sbx documents none.
const (
	warnPercent = 85
	highPercent = 95
	// lowRoot is the free space under which the root filesystem is high
	// whatever its percentage.
	lowRoot = uint64(1) << 30
)

// smallCache is the size under which emptying a cache is not worth
// suggesting.
//
//declscope:shared // measure_linux.go will not call a timed-out sum this small a size
const smallCache = uint64(1) << 20

// Kind says whose disk a filesystem is.
type Kind string

// The kinds. Only the guest ones are judged.
const (
	GuestRoot   Kind = "guest-root"
	GuestDocker Kind = "guest-docker"
	GuestVolume Kind = "guest-volume"
	HostShared  Kind = "host-shared"
)

// Amount is a capacity in bytes or a number of inodes. Total may exceed
// Used plus Available by what the filesystem reserves.
type Amount struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"`
	Available uint64 `json:"available"`
	// UsedPercent is Used over Used plus Available, rounded up as df does.
	UsedPercent int `json:"usedPercent"`
}

// newAmount checks the numbers and works out the percentage. Numbers that
// cannot be a filesystem's (such as the zero inodes some report) are
// unknown, so it returns nil.
//
//declscope:shared // measure_linux.go and snapshot.go build every amount with it
func newAmount(total, used, available uint64) *Amount {
	const most = uint64(1) << 57 // keeps used*100 inside uint64
	if total == 0 || total > most || used > total || available > total-used || used+available == 0 {
		return nil
	}
	sum := used + available
	return &Amount{Total: total, Used: used, Available: available, UsedPercent: int((used*100 + sum - 1) / sum)}
}

// Filesystem is one disk as seen from inside the sandbox. A nil amount was
// not read.
type Filesystem struct {
	Kind   Kind    `json:"kind"`
	Label  string  `json:"label"`
	Bytes  *Amount `json:"bytes"`
	Inodes *Amount `json:"inodes"`
}

// CacheSize is how much a known cache holds on the root filesystem.
type CacheSize struct {
	ID string `json:"id"`
	// Bytes is nil when unknown; Partial marks a lower bound.
	Bytes   *uint64 `json:"bytes"`
	Partial bool    `json:"partial,omitempty"`
}

// Snapshot is what was read, in the guest or from a file.
type Snapshot struct {
	// Source is guest, snapshot-json, snapshot-df, or none.
	Source string
	// Problem explains in Japanese why nothing was read.
	Problem string
	// MeasuredAt is zero when unknown.
	MeasuredAt  time.Time
	Filesystems []Filesystem
	Caches      []CacheSize
}

// Report is the diagnosis.
type Report struct {
	Source     string     `json:"source"`
	Problem    string     `json:"problem,omitempty"`
	MeasuredAt *time.Time `json:"measuredAt"`
	// Status is that of the guest's root filesystem: ok, medium, high, or
	// unknown.
	Status string `json:"status"`
	// Filesystems lists the guest's disks, then the host's.
	Filesystems []Filesystem `json:"filesystems"`
	Findings    []Finding    `json:"findings"`
	Caches      []CacheSize  `json:"caches"`
	Candidates  []Candidate  `json:"cleanupCandidates"`
	// Protected lists what must not be deleted to make room.
	Protected []string `json:"protected"`
	Checks    []Check  `json:"checks"`
	Notes     []string `json:"notes"`
}

// Finding is one judgement about a guest filesystem.
type Finding struct {
	Severity sbxenv.Severity `json:"severity"`
	Kind     string          `json:"kind"`
	Title    string          `json:"title"`
	Evidence string          `json:"evidence"`
}

// Candidate is a cache a person may empty. sbxray never runs Command.
type Candidate struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	Bytes   *uint64 `json:"bytes"`
	Partial bool    `json:"partial,omitempty"`
	Command string  `json:"command"`
	Caution string  `json:"caution"`
	Source  string  `json:"source"`
}

// Check is a read-only command a person can run to learn more.
type Check struct {
	Command string `json:"command"`
	Purpose string `json:"purpose"`
}

// Diagnose judges the guest's filesystems in s. A value that was not read
// stays unknown, and the host's free space is never taken for the guest's.
func Diagnose(s Snapshot) Report {
	r := Report{Source: s.Source, Problem: s.Problem, Findings: []Finding{}, Caches: s.Caches, Candidates: candidates(s.Caches),
		Protected: []string{
			"データベースのデータと Docker のボリューム。docker volume prune や docker system prune --volumes を空き確保に使わないでください。",
			"コミットや push をしていない変更、git の stash と worktree。",
			"エージェントの会話の履歴と認証の設定。",
			"/tmp や /var/tmp にある作業中のファイル。実行中のプロセスが使っていることがあります。",
		},
		Checks: []Check{
			{"df -h / /var/lib/docker", "ゲストの中で、ルートと Docker のデータの空きを見る"},
			{"df -i /", "ゲストの中で、ルートの inode の残りを見る"},
			{"docker system df", "ゲストの中で、Docker のイメージ・コンテナ・ボリュームの使用量を見る"},
		},
		Notes: []string{
			fmt.Sprintf("警告の基準は sbxray が決めたものです。使用率 %d%% 以上を medium、%d%% 以上を high とし、ルートは空きが 1 GiB を切ったときも high とします。", warnPercent, highPercent),
			"使用率は df と同じく、使用量 ÷（使用量 + 空き）を切り上げた値です。",
			"sandbox の / の大きさは既定で 20 GB です。変えるには sandbox を作る前にホストで DOCKER_SANDBOXES_ROOT_SIZE を設定します（" + refSpace + "）。作り直すと sandbox の中のデータは消えるため、データベースなどは先に外へ書き出してください。",
			"sbxray は何も消さず、sandbox も止めません。示したコマンドは確かめたうえで自分で実行するためのものです。",
		}}
	if r.Caches == nil {
		r.Caches = []CacheSize{}
	}
	if !s.MeasuredAt.IsZero() {
		t := s.MeasuredAt.UTC().Truncate(time.Second)
		r.MeasuredAt = &t
	}
	hostSizes := map[uint64]bool{}
	for _, f := range s.Filesystems {
		if f.Kind == HostShared {
			// Every directory shared from one host disk reports that
			// disk, so one row per size is enough.
			if f.Bytes == nil || hostSizes[f.Bytes.Total] {
				continue
			}
			hostSizes[f.Bytes.Total] = true
		}
		r.Filesystems = append(r.Filesystems, f)
	}
	switch {
	case has(r.Filesystems, GuestDocker):
		r.Notes = append(r.Notes, "Docker のデータは / とは別のディスクにあるため、イメージやコンテナを消しても / の空きは増えません。")
	case s.Source == "guest" && has(r.Filesystems, GuestRoot):
		r.Notes = append(r.Notes, "/var/lib/docker は別のディスクとしてマウントされていません。そこにあるデータは / の容量を使います。")
	}
	for _, k := range []Kind{GuestRoot, GuestDocker, HostShared} {
		if !has(r.Filesystems, k) {
			r.Filesystems = append(r.Filesystems, Filesystem{Kind: k})
		}
	}
	sort.SliceStable(r.Filesystems, func(i, j int) bool { return kindRank(r.Filesystems[i].Kind) < kindRank(r.Filesystems[j].Kind) })
	volumes, hosts := 0, 0
	for i := range r.Filesystems {
		f := &r.Filesystems[i]
		switch f.Kind {
		case GuestRoot:
			f.Label = "ゲストのルート（/）"
		case GuestDocker:
			f.Label = "ゲストの Docker のデータ（/var/lib/docker）"
		case GuestVolume:
			volumes++
			f.Label = fmt.Sprintf("ゲストのほかのボリューム %d", volumes)
		case HostShared:
			hosts++
			f.Label = fmt.Sprintf("ホストと共有しているディスク %d", hosts)
		}
		r.Findings = append(r.Findings, judge(*f)...)
	}
	r.Status = status(r.Filesystems[0], r.Findings)
	if r.Status == "ok" {
		title := "ゲストのルートに逼迫の兆候は見当たりません"
		if r.Filesystems[0].Inodes == nil {
			title = "ゲストのルートの容量に逼迫の兆候は見当たりません（inode は不明）"
		}
		r.Findings = append(r.Findings, Finding{sbxenv.SeverityInfo, "root-ok", title, spaceText(r.Filesystems[0].Bytes)})
	}
	sort.SliceStable(r.Findings, func(i, j int) bool { return r.Findings[i].Severity.Rank() > r.Findings[j].Severity.Rank() })
	return r
}

// has reports whether list has a filesystem of kind k.
//
//declscope:shared // measure_linux.go and snapshot.go look for the root the same way
func has(list []Filesystem, k Kind) bool {
	for _, f := range list {
		if f.Kind == k {
			return true
		}
	}
	return false
}

func kindRank(k Kind) int {
	switch k {
	case GuestRoot:
		return 0
	case GuestDocker:
		return 1
	case GuestVolume:
		return 2
	}
	return 3
}

func judge(f Filesystem) []Finding {
	if f.Kind == HostShared {
		return nil
	}
	var out []Finding
	if a := f.Bytes; a != nil {
		sev := severity(a.UsedPercent)
		if f.Kind == GuestRoot && a.Available < lowRoot {
			sev = sbxenv.SeverityHigh
		}
		if sev != "" {
			out = append(out, Finding{sev, string(f.Kind) + "-space", subject(f.Label) + "空きが少なくなっています", spaceText(a)})
		}
	}
	if a := f.Inodes; a != nil {
		if sev := severity(a.UsedPercent); sev != "" {
			out = append(out, Finding{sev, string(f.Kind) + "-inodes", subject(f.Label) + " inode が少なくなっています",
				fmt.Sprintf("inode の使用率 %d%%、残り %d（全体 %d）。容量が空いていても、inode がなくなると新しいファイルを作れません。", a.UsedPercent, a.Available, a.Total)})
		}
	}
	return out
}

// subject joins a label to what follows it; only a label ending in a number
// takes a space before the particle.
func subject(label string) string {
	if strings.HasSuffix(label, "）") {
		return label + "の"
	}
	return label + " の"
}

func severity(percent int) sbxenv.Severity {
	switch {
	case percent >= highPercent:
		return sbxenv.SeverityHigh
	case percent >= warnPercent:
		return sbxenv.SeverityMedium
	}
	return ""
}

func status(root Filesystem, findings []Finding) string {
	worst := "ok"
	for _, f := range findings {
		if f.Kind != string(GuestRoot)+"-space" && f.Kind != string(GuestRoot)+"-inodes" {
			continue
		}
		if f.Severity == sbxenv.SeverityHigh {
			return "high"
		}
		worst = "medium"
	}
	if worst == "ok" && root.Bytes == nil {
		return "unknown"
	}
	return worst
}

func spaceText(a *Amount) string {
	return fmt.Sprintf("使用率 %d%%、空き %s（全体 %s）。", a.UsedPercent, memory.FormatBytes(a.Available), memory.FormatBytes(a.Total))
}

// candidates offers the known caches worth emptying, largest first and
// those of unknown size last.
func candidates(sizes []CacheSize) []Candidate {
	out := []Candidate{}
	for _, s := range sizes {
		if s.Bytes != nil && *s.Bytes < smallCache {
			continue
		}
		for _, c := range caches {
			if c.id == s.ID {
				out = append(out, Candidate{c.id, c.label, s.Bytes, s.Partial, c.command, c.caution, c.source})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Bytes, out[j].Bytes
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		return *a > *b
	})
	return out
}
