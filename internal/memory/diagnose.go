package memory

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

// Where the rules below come from. Every number this file uses that is not
// read from the host or a file is quoted from these pages.
const (
	// refCreate documents --memory: "Minimum: 512 MiB. Default: 50% of
	// host memory, clamped to 512 MiB–32 GiB. Maximum: host memory.
	// Warns above 75% of host memory".
	refCreate = "https://docs.docker.com/reference/cli/sbx/create/"
	// refTrouble documents `running (not responding)`, sbx df, and the
	// dry runs of sbx prune and sbx template prune.
	refTrouble = "https://docs.docker.com/ai/sandboxes/troubleshooting/"
	// refUsage documents the dashboard that shows each sandbox's memory
	// usage, and what sbx rm deletes.
	refUsage = "https://docs.docker.com/ai/sandboxes/usage/"
)

const (
	mib        = uint64(1) << 20
	gib        = uint64(1) << 30
	minLimit   = 512 * mib
	maxDefault = 32 * gib
)

// Entry is one sandbox or declaration to diagnose.
type Entry struct {
	// Name is the name to show; it may be <redacted>-N under strict
	// redaction.
	Name string
	// Declared is true when an environment file declares the sandbox.
	Declared bool
	// ParseError is true when its environment files could not be resolved.
	ParseError bool
	// Memory is sandboxOptions.memory as resolved; MemorySet is false when
	// the declaration leaves it unset.
	Memory    string
	MemorySet bool
	// Created is true when sbx ls lists the sandbox.
	Created bool
	// Status, LastUsedAt, and Ports come from sbx ls.
	Status     string
	LastUsedAt string
	Ports      int
}

// Input is everything one diagnosis looks at.
type Input struct {
	Now  time.Time
	Host Host
	// LiveQueried is true when sbx was asked (--live); LiveAvailable when
	// sbx ls answered. LiveProblem says why it did not.
	LiveQueried   bool
	LiveAvailable bool
	LiveProblem   string
	Entries       []Entry
}

// Report is the diagnosis. Guest usage, limits, and host state are kept in
// separate fields so that none is read as another.
type Report struct {
	Host Host      `json:"host"`
	Live LiveState `json:"live"`
	// Sandboxes are the rows, running ones first.
	Sandboxes []Row  `json:"sandboxes"`
	Totals    Totals `json:"totals"`
	// Findings are the signs found, most severe first.
	Findings []Finding `json:"findings"`
	// StopAdvice says whether the host state calls for stopping anything.
	StopAdvice     string       `json:"stopAdvice"`
	StopCandidates []Suggestion `json:"stopCandidates"`
	LimitReviews   []Suggestion `json:"limitReviews"`
	// DiskCandidates and DiskCommands are about disk space, not memory.
	DiskCandidates []Suggestion `json:"diskCandidates"`
	DiskCommands   []Command    `json:"diskCommands"`
	// Notes are the limits of this diagnosis.
	Notes []string `json:"notes"`
}

// LiveState says whether sbx was asked and answered.
type LiveState struct {
	Queried   bool   `json:"queried"`
	Available bool   `json:"available"`
	Problem   string `json:"problem,omitempty"`
}

// Row is one sandbox or declaration.
type Row struct {
	Name string `json:"name"`
	// State is running, stopped, unknown, not-created, declared (not
	// checked against sbx), or parse-error.
	State      string `json:"state"`
	StateLabel string `json:"stateLabel"`
	Declared   bool   `json:"declared"`
	// GuestUsageBytes is the memory used inside the sandbox. sbx's
	// listings do not report it, so it is always null.
	GuestUsageBytes *uint64 `json:"guestUsageBytes"`
	Limit           Limit   `json:"limit"`
	LastUsedAt      string  `json:"lastUsedAt,omitempty"`
	// IdleDays is the whole days since LastUsedAt, when it could be read.
	IdleDays       *int `json:"idleDays,omitempty"`
	PublishedPorts int  `json:"publishedPorts"`
}

// Limit is the memory limit of a sandbox and where the value comes from.
type Limit struct {
	// Source is declared, default-estimate, or unknown.
	Source string `json:"source"`
	// Declared is sandboxOptions.memory as written.
	Declared string  `json:"declared,omitempty"`
	Bytes    *uint64 `json:"bytes"`
	Note     string  `json:"note"`
}

// Totals counts the rows and adds up the limits of running sandboxes.
type Totals struct {
	Running    int `json:"running"`
	Stopped    int `json:"stopped"`
	NotCreated int `json:"notCreated"`
	Other      int `json:"other"`
	// RunningLimitBytes adds the known limits of running sandboxes;
	// RunningLimitUnknown counts the running ones whose limit is unknown.
	RunningLimitBytes   uint64 `json:"runningLimitBytes"`
	RunningLimitUnknown int    `json:"runningLimitUnknown"`
	// RunningLimitPercent is RunningLimitBytes as a percentage of the
	// host's physical memory, when that is known.
	RunningLimitPercent *int `json:"runningLimitPercentOfHost,omitempty"`
}

// Finding is one sign of memory pressure or a limit worth a look.
type Finding struct {
	Severity sbxenv.Severity `json:"severity"`
	Kind     string          `json:"kind"`
	Title    string          `json:"title"`
	Evidence []string        `json:"evidence"`
	// Subject is the sandbox the finding is about; empty for the host.
	Subject string `json:"subject,omitempty"`
	Source  string `json:"source,omitempty"`
}

// Suggestion is a sandbox worth a look and why. Command, when set, is for
// a person to run; sbxray never runs it.
type Suggestion struct {
	Name    string   `json:"name"`
	Reasons []string `json:"reasons"`
	Command string   `json:"command,omitempty"`
}

// Command is a documented command a person can run to learn more.
type Command struct {
	Command string `json:"command"`
	Purpose string `json:"purpose"`
	Source  string `json:"source"`
}

// Diagnose turns what was read into findings and suggestions. It invents no
// value: what was not read is reported as unknown.
func Diagnose(in Input) Report {
	r := Report{Host: in.Host, Live: LiveState{Queried: in.LiveQueried, Available: in.LiveAvailable, Problem: in.LiveProblem},
		Findings: []Finding{}, StopCandidates: []Suggestion{}, LimitReviews: []Suggestion{}, DiskCandidates: []Suggestion{}}
	if r.Host.Pressure == "" {
		r.Host.Pressure = PressureUnknown
	}
	host := r.Host.TotalBytes
	usedDefault := false
	for _, e := range in.Entries {
		row := Row{Name: e.Name, Declared: e.Declared, PublishedPorts: e.Ports}
		row.State, row.StateLabel = state(e, in.LiveQueried, in.LiveAvailable)
		row.Limit = limitOf(e, host)
		usedDefault = usedDefault || row.Limit.Source == "default-estimate"
		// Only a time that parses is kept, rewritten: sbx's text is never
		// copied, as nothing else sbx reports is under strict redaction.
		if t, err := time.Parse(time.RFC3339, e.LastUsedAt); err == nil && !t.After(in.Now) {
			days := int(in.Now.Sub(t) / (24 * time.Hour))
			row.LastUsedAt, row.IdleDays = t.UTC().Format(time.RFC3339), &days
		}
		r.Sandboxes = append(r.Sandboxes, row)
	}
	sort.SliceStable(r.Sandboxes, func(i, j int) bool {
		a, b := stateRank(r.Sandboxes[i].State), stateRank(r.Sandboxes[j].State)
		if a != b {
			return a < b
		}
		return r.Sandboxes[i].Name < r.Sandboxes[j].Name
	})
	r.Totals = totals(r.Sandboxes, host)

	r.hostFindings()
	overcommit := r.overcommitFinding(host)
	r.rowFindings(host)
	signs := r.Host.Pressure == PressureWarning || r.Host.Pressure == PressureCritical ||
		(r.Host.Swap != nil && r.Host.Swap.UsedBytes > 0) || overcommit
	if !signs && r.Host.Pressure == PressureNormal && r.Host.Swap != nil {
		r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityInfo, Kind: "no-pressure",
			Title:    "ホストにメモリ圧迫の兆候は見当たりません",
			Evidence: []string{"メモリ圧力は normal、スワップの使用は 0 です。"}})
	}
	sort.SliceStable(r.Findings, func(i, j int) bool { return r.Findings[i].Severity.Rank() > r.Findings[j].Severity.Rank() })

	switch {
	case !in.LiveAvailable:
		r.StopAdvice = "稼働中の sandbox を sbx から読んでいないため、止める候補は出していません。"
	case signs:
		r.StopAdvice = "圧迫の兆候があります。使っていない sandbox から止めることを検討してください（sbxray は止めません）。"
	case r.Host.Pressure == PressureNormal:
		r.StopAdvice = "ホストのメモリ圧力は normal です。急いで止める必要は見当たりません。"
	default:
		r.StopAdvice = "ホストのメモリ圧力が不明なため、止める必要があるかは判断していません。"
	}
	if in.LiveAvailable {
		r.StopCandidates = stopCandidates(r.Sandboxes)
		r.DiskCandidates = diskCandidates(r.Sandboxes)
	}
	r.LimitReviews = limitReviews(r.Sandboxes, r.Findings, overcommit)
	r.DiskCommands = []Command{
		{"sbx df", "イメージ・コンテナ・ボリュームのディスク使用量と、消せる量の見積もりを見る", refTrouble},
		{"sbx prune --dry-run", "停止中の sandbox のうち、sbx prune で消えるものを消さずに確かめる", refTrouble},
		{"sbx template prune --dry-run", "使われていないイメージのうち、消えるものを消さずに確かめる", refTrouble},
	}
	r.Notes = notes(in, usedDefault)
	return r
}

// FormatBytes writes a size the way the report shows it.
func FormatBytes(n uint64) string {
	if n >= gib {
		return strconv.FormatFloat(float64(n)/float64(gib), 'f', 1, 64) + " GiB"
	}
	return strconv.FormatUint(n/mib, 10) + " MiB"
}

func state(e Entry, queried, available bool) (code, label string) {
	if e.ParseError {
		return "parse-error", "解析エラー"
	}
	if !e.Created {
		if queried && available {
			return "not-created", "宣言のみ（未作成）"
		}
		return "declared", "宣言（稼働状態は未確認）"
	}
	s := strings.ToLower(strings.TrimSpace(e.Status))
	switch {
	case strings.HasPrefix(s, "running") && strings.Contains(s, "not responding"):
		return "running", "稼働中（応答なし）"
	case s == "running" || s == "started" || s == "active":
		return "running", "稼働中"
	case s == "stopped" || s == "exited" || s == "hibernated" || s == "paused":
		return "stopped", "停止中"
	}
	return "unknown", "状態不明"
}

func stateRank(s string) int {
	switch s {
	case "running":
		return 0
	case "stopped":
		return 1
	case "unknown":
		return 2
	case "not-created", "declared":
		return 3
	}
	return 4
}

var limitPattern = regexp.MustCompile(`^([0-9]+)([kKmMgGtT])$`)

// parseLimit reads a limit in the binary units sbx documents ("512m",
// "8g"). A form the documentation does not show, such as a bare number or
// a fraction, is not guessed at.
func parseLimit(s string) (uint64, bool) {
	m := limitPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	shift := map[string]uint{"k": 10, "m": 20, "g": 30, "t": 40}[strings.ToLower(m[2])]
	if n > (^uint64(0))>>shift {
		return 0, false
	}
	return n << shift, true
}

func limitOf(e Entry, host *uint64) Limit {
	switch {
	case e.ParseError:
		return Limit{Source: "unknown", Note: "宣言ファイルを解析できなかったため不明です。"}
	case !e.Declared:
		return Limit{Source: "unknown", Note: "宣言ファイルが見つからないため不明です。"}
	case e.MemorySet:
		if n, ok := parseLimit(e.Memory); ok {
			return Limit{Source: "declared", Declared: e.Memory, Bytes: &n, Note: "宣言ファイルの sandboxOptions.memory です。"}
		}
		if strings.Contains(e.Memory, "<redacted>") {
			return Limit{Source: "unknown", Declared: e.Memory, Note: "宣言の値が伏せられているため不明です。"}
		}
		return Limit{Source: "unknown", Declared: e.Memory, Note: "宣言の値を 512m や 8g のような形として読めないため、合計に入れていません。"}
	case host == nil:
		return Limit{Source: "unknown", Note: "宣言は sandboxOptions.memory を指定していません。既定値はホストのメモリの 50% ですが、ホストのメモリが不明なため値も不明です。"}
	}
	n := min(max(*host/2, minLimit), maxDefault)
	return Limit{Source: "default-estimate", Bytes: &n, Note: "宣言は sandboxOptions.memory を指定していません。既定値（ホストのメモリの 50%、512 MiB〜32 GiB）から見込んだ値です。"}
}

func totals(rows []Row, host *uint64) Totals {
	var t Totals
	for _, row := range rows {
		switch row.State {
		case "running":
			t.Running++
			if row.Limit.Bytes != nil {
				t.RunningLimitBytes += *row.Limit.Bytes
			} else {
				t.RunningLimitUnknown++
			}
		case "stopped":
			t.Stopped++
		case "not-created":
			t.NotCreated++
		default:
			t.Other++
		}
	}
	if host != nil && *host > 0 && t.Running > t.RunningLimitUnknown {
		p := int(t.RunningLimitBytes * 100 / *host)
		t.RunningLimitPercent = &p
	}
	return t
}

func (r *Report) hostFindings() {
	switch r.Host.Pressure {
	case PressureCritical:
		r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityHigh, Kind: "host-pressure",
			Title:    "ホストのメモリ圧力が critical です",
			Evidence: []string{"macOS の kern.memorystatus_vm_pressure_level が critical を示しています。"}})
	case PressureWarning:
		r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityMedium, Kind: "host-pressure",
			Title:    "ホストのメモリ圧力が warning です",
			Evidence: []string{"macOS の kern.memorystatus_vm_pressure_level が warning を示しています。"}})
	}
	if s := r.Host.Swap; s != nil && s.UsedBytes > 0 {
		r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityLow, Kind: "host-swap",
			Title:    "ホストがスワップを使っています",
			Evidence: []string{fmt.Sprintf("スワップの使用 %s（全体 %s）。macOS の vm.swapusage の値です。", FormatBytes(s.UsedBytes), FormatBytes(s.TotalBytes))}})
	}
}

// overcommitFinding reports running sandboxes whose limits add up to more
// than the host's physical memory.
func (r *Report) overcommitFinding(host *uint64) bool {
	t := r.Totals
	if host == nil || t.Running < 2 || t.RunningLimitBytes <= *host {
		return false
	}
	ev := []string{fmt.Sprintf("稼働中 %d 台の上限の合計 %s は、ホストの物理メモリ %s を超えています。", t.Running, FormatBytes(t.RunningLimitBytes), FormatBytes(*host)),
		"上限は使用量ではありません。全台が同時に上限近くまで使うと、ホストのメモリが足りなくなります。"}
	if t.RunningLimitUnknown > 0 {
		ev = append(ev, fmt.Sprintf("このほかに上限が不明な稼働中の sandbox が %d 台あります。", t.RunningLimitUnknown))
	}
	r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityMedium, Kind: "limits-exceed-host",
		Title: "稼働中の sandbox の上限の合計が、ホストのメモリを超えています", Evidence: ev, Source: refCreate})
	return true
}

func (r *Report) rowFindings(host *uint64) {
	for _, row := range r.Sandboxes {
		if row.StateLabel == "稼働中（応答なし）" {
			r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityMedium, Kind: "not-responding", Subject: row.Name,
				Title:    "応答していない sandbox があります",
				Evidence: []string{"sbx ls が running (not responding) と報告しています。公式の対処はその sandbox を止めてから sbx run --name で起動し直すことです。"},
				Source:   refTrouble})
		}
		if row.Limit.Source != "declared" || row.Limit.Bytes == nil {
			continue
		}
		n := *row.Limit.Bytes
		switch {
		case n < minLimit:
			r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityLow, Kind: "limit-below-minimum", Subject: row.Name,
				Title:    "宣言の上限が sbx の最小値を下回っています",
				Evidence: []string{fmt.Sprintf("宣言 %s。公式の最小値は 512 MiB です。", row.Limit.Declared)}, Source: refCreate})
		case host != nil && n > *host:
			r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityMedium, Kind: "limit-above-host", Subject: row.Name,
				Title:    "宣言の上限がホストのメモリを超えています",
				Evidence: []string{fmt.Sprintf("宣言 %s（%s）、ホスト %s。公式の最大値はホストのメモリです。", row.Limit.Declared, FormatBytes(n), FormatBytes(*host))}, Source: refCreate})
		case host != nil && n > *host-*host/4:
			r.Findings = append(r.Findings, Finding{Severity: sbxenv.SeverityLow, Kind: "limit-above-75-percent", Subject: row.Name,
				Title:    "宣言の上限がホストのメモリの 75% を超えています",
				Evidence: []string{fmt.Sprintf("宣言 %s（%s）、ホスト %s。sbx はホストの 75%% を超える上限に警告を出します。", row.Limit.Declared, FormatBytes(n), FormatBytes(*host))}, Source: refCreate})
		}
	}
}

// stopCandidates lists running sandboxes, the longest unused first, then
// the largest limit. It only suggests; deciding is the person's.
func stopCandidates(rows []Row) []Suggestion {
	var running []Row
	for _, row := range rows {
		if row.State == "running" {
			running = append(running, row)
		}
	}
	sort.SliceStable(running, func(i, j int) bool {
		a, b := running[i], running[j]
		if (a.IdleDays == nil) != (b.IdleDays == nil) {
			return a.IdleDays != nil
		}
		if a.IdleDays != nil && *a.IdleDays != *b.IdleDays {
			return *a.IdleDays > *b.IdleDays
		}
		return limitBytes(a) > limitBytes(b)
	})
	out := []Suggestion{}
	for _, row := range running {
		reasons := []string{lastUsed(row), limitReason(row)}
		if row.PublishedPorts > 0 {
			reasons = append(reasons, fmt.Sprintf("公開しているポートが %d 個あります。止めると、そのポートで提供しているものにも届かなくなります。", row.PublishedPorts))
		}
		if !row.Declared {
			reasons = append(reasons, "宣言ファイルが見つかりません。")
		}
		out = append(out, Suggestion{Name: row.Name, Reasons: reasons, Command: manual("sbx stop", row.Name)})
	}
	return out
}

func diskCandidates(rows []Row) []Suggestion {
	var stopped []Row
	for _, row := range rows {
		if row.State == "stopped" {
			stopped = append(stopped, row)
		}
	}
	sort.SliceStable(stopped, func(i, j int) bool {
		a, b := stopped[i], stopped[j]
		if (a.IdleDays == nil) != (b.IdleDays == nil) {
			return a.IdleDays != nil
		}
		return a.IdleDays != nil && *a.IdleDays > *b.IdleDays
	})
	out := []Suggestion{}
	for _, row := range stopped {
		reasons := []string{"停止中です。sandbox のディスク使用量は sbx ls が返さないため不明です。", lastUsed(row)}
		if !row.Declared {
			reasons = append(reasons, "宣言ファイルが見つからないため、同じ設定で作り直せるかを sbxray では確かめられません。")
		}
		out = append(out, Suggestion{Name: row.Name, Reasons: reasons})
	}
	return out
}

func limitReviews(rows []Row, findings []Finding, overcommit bool) []Suggestion {
	reasons := map[string][]string{}
	var order []string
	add := func(name, reason string) {
		if _, ok := reasons[name]; !ok {
			order = append(order, name)
		}
		reasons[name] = append(reasons[name], reason)
	}
	for _, f := range findings {
		if f.Subject != "" && strings.HasPrefix(f.Kind, "limit-") {
			add(f.Subject, f.Title+"。")
		}
	}
	for _, row := range rows {
		if row.Declared && row.Limit.Source == "unknown" && row.Limit.Declared != "" && !strings.Contains(row.Limit.Declared, "<redacted>") {
			add(row.Name, "宣言の sandboxOptions.memory（"+row.Limit.Declared+"）を、512m や 8g のような形として読めません。")
		}
	}
	if overcommit {
		var big []Row
		for _, row := range rows {
			if row.State == "running" && row.Limit.Source != "unknown" && row.Limit.Bytes != nil {
				big = append(big, row)
			}
		}
		sort.SliceStable(big, func(i, j int) bool { return *big[i].Limit.Bytes > *big[j].Limit.Bytes })
		for _, row := range big {
			add(row.Name, "稼働中の上限の合計がホストを超えています。この sandbox の上限は "+limitText(row)+" です。")
		}
	}
	out := []Suggestion{}
	for _, name := range order {
		out = append(out, Suggestion{Name: name, Reasons: reasons[name]})
	}
	return out
}

func notes(in Input, usedDefault bool) []string {
	out := []string{
		"ゲスト（sandbox の中）のメモリ使用量は、sbxray が実行する sbx の一覧コマンドでは取得できないため、不明としています。各 sandbox の使用量は引数なしで sbx を実行したときのダッシュボードで見られます（" + refUsage + "）。",
		"上限は宣言ファイルの sandboxOptions.memory で、使用量ではありません。宣言のない sandbox、sbx create の --memory で作った sandbox、作成後に宣言を変えた sandbox では実際の上限と違うことがあります。",
		"上限の変更が既存の sandbox にいつ反映されるかは、公式ドキュメントで確かめられなかったため示していません。",
		"ホストの値（物理メモリ・スワップ・メモリ圧力）は、sandbox の使用量とは別のものです。ホスト全体の状態で、sandbox 以外のアプリの分も含みます。",
		"cloud の sandbox は数えていません（cloud の sandbox は sbx --cloud ls で別に一覧します）。",
	}
	if usedDefault {
		out = append(out, "「既定値から見込んだ上限」は公式の説明（"+refCreate+"）といまのホストの物理メモリから計算した値です。")
	}
	if !in.LiveQueried {
		out = append(out, "稼働状態は調べていません。--live を付けると、読み取りだけの sbx の一覧コマンドで調べ、止める候補とディスク整理の候補を出します。")
	}
	out = append(out, "sbxray は sandbox を止めたり消したり、設定を変えたりしません。示したコマンドは確かめたうえで自分で実行するためのものです。")
	return out
}

func lastUsed(row Row) string {
	if row.IdleDays == nil {
		return "最終使用: 不明"
	}
	return fmt.Sprintf("最終使用: %s（%d 日前）", row.LastUsedAt[:len("2006-01-02")], *row.IdleDays)
}

func limitReason(row Row) string {
	switch row.Limit.Source {
	case "declared":
		return "上限: " + limitText(row) + "（宣言）"
	case "default-estimate":
		return "上限: " + limitText(row) + "（既定値から見込んだ値）"
	}
	return "上限: 不明"
}

func limitText(row Row) string {
	if row.Limit.Bytes == nil {
		return "不明"
	}
	return FormatBytes(*row.Limit.Bytes)
}

func limitBytes(row Row) uint64 {
	if row.Limit.Bytes == nil {
		return 0
	}
	return *row.Limit.Bytes
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// manual is a command for a person to run on the named sandbox, or nothing
// when the name is hidden or would need quoting.
func manual(cmd, name string) string {
	if !plainName.MatchString(name) {
		return ""
	}
	return cmd + " " + name
}
