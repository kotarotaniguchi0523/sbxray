package text

import (
	"fmt"
	"io"
	"strings"

	"github.com/kotarotaniguchi0523/sbxray/internal/memory"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/model"
)

// WriteMemory renders a memory diagnosis. The host, the limits, and the
// guest usage are printed under separate headings so none is read as
// another.
func WriteMemory(w io.Writer, r memory.Report) error {
	b := &strings.Builder{}
	esc := model.EscapeControl
	fmt.Fprintln(b, "sbxray: メモリの診断（読み取りだけ。sandbox を止めたり消したり、設定を変えたりしません）")

	section(b, "ホスト（sandbox を動かしているマシン。sandbox の中ではない）")
	if r.Host.Source != "" {
		fmt.Fprintf(b, "  読み取り元: %s\n", r.Host.Source)
	}
	total := "不明"
	if r.Host.TotalBytes != nil {
		total = memory.FormatBytes(*r.Host.TotalBytes)
	}
	fmt.Fprintf(b, "  物理メモリ: %s\n", total)
	fmt.Fprintf(b, "  メモリ圧力: %s\n", pressureLabel(r.Host.Pressure))
	swap := "不明"
	if s := r.Host.Swap; s != nil {
		swap = fmt.Sprintf("%s 使用（全体 %s）", memory.FormatBytes(s.UsedBytes), memory.FormatBytes(s.TotalBytes))
	}
	fmt.Fprintf(b, "  スワップ: %s\n", swap)
	if r.Host.Problem != "" {
		fmt.Fprintf(b, "  %s\n", esc(r.Host.Problem))
	}

	section(b, "sandbox ごとの上限とゲスト内の使用量")
	if r.Live.Problem != "" {
		fmt.Fprintf(b, "  %s\n", esc(r.Live.Problem))
	}
	if len(r.Sandboxes) == 0 {
		fmt.Fprintln(b, "  (宣言ファイルも sandbox も見つかりません)")
	}
	for _, row := range r.Sandboxes {
		limit := "不明"
		switch {
		case row.Limit.Bytes != nil && row.Limit.Source == "declared":
			limit = memory.FormatBytes(*row.Limit.Bytes) + "（宣言 " + esc(row.Limit.Declared) + "）"
		case row.Limit.Bytes != nil:
			limit = memory.FormatBytes(*row.Limit.Bytes) + "（既定値から見込んだ値）"
		case row.Limit.Declared != "":
			limit = "不明（宣言 " + esc(row.Limit.Declared) + "）"
		}
		fmt.Fprintf(b, "  %s  %s\n", esc(row.Name), row.StateLabel)
		fmt.Fprintf(b, "       上限: %s\n", limit)
		if row.Limit.Bytes == nil {
			fmt.Fprintf(b, "       %s\n", row.Limit.Note)
		}
		fmt.Fprintln(b, "       ゲスト内の使用量: 不明")
	}
	t := r.Totals
	if r.Live.Available {
		line := fmt.Sprintf("  稼働中 %d 台・停止中 %d 台・未作成 %d 台", t.Running, t.Stopped, t.NotCreated)
		if t.Running > 0 {
			line += "。稼働中の上限の合計 " + memory.FormatBytes(t.RunningLimitBytes)
			if t.RunningLimitPercent != nil {
				line += fmt.Sprintf("（ホストの %d%%）", *t.RunningLimitPercent)
			}
			if t.RunningLimitUnknown > 0 {
				line += fmt.Sprintf("、上限不明 %d 台", t.RunningLimitUnknown)
			}
		}
		fmt.Fprintln(b, line)
	}

	section(b, "診断")
	if len(r.Findings) == 0 {
		fmt.Fprintln(b, "  (判断に使える値がそろわないため、診断はありません)")
	}
	for _, f := range r.Findings {
		subject := ""
		if f.Subject != "" {
			subject = esc(f.Subject) + ": "
		}
		fmt.Fprintf(b, "  %s %s%s\n", model.SeverityTag(f.Severity), subject, f.Title)
		for _, e := range f.Evidence {
			fmt.Fprintf(b, "       根拠: %s\n", esc(e))
		}
		if f.Source != "" {
			fmt.Fprintf(b, "       出典: %s\n", f.Source)
		}
	}

	section(b, "止める候補（優先順。sbxray は止めません）")
	fmt.Fprintf(b, "  %s\n", r.StopAdvice)
	suggestions(b, r.StopCandidates, "手動で止めるなら")

	section(b, "上限を見直す候補")
	if len(r.LimitReviews) == 0 {
		fmt.Fprintln(b, "  (なし)")
	}
	suggestions(b, r.LimitReviews, "")

	section(b, "ディスク整理の候補（メモリとは別の話です）")
	if !r.Live.Available {
		fmt.Fprintln(b, "  稼働状態を sbx から読んでいないため、候補は出していません。")
	} else if len(r.DiskCandidates) == 0 {
		fmt.Fprintln(b, "  (停止中の sandbox はありません)")
	}
	suggestions(b, r.DiskCandidates, "")
	fmt.Fprintln(b, "  使用量を確かめるコマンド（sbxray は実行しません）")
	for _, c := range r.DiskCommands {
		fmt.Fprintf(b, "    %s（%s）\n", c.Command, c.Purpose)
	}
	fmt.Fprintln(b, "  sandbox の中のルート（/）の空きは、その sandbox の中で sbxray disk diagnose を実行すると分かります。")

	section(b, "この診断の制限")
	for _, n := range r.Notes {
		fmt.Fprintf(b, "  - %s\n", n)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func suggestions(b *strings.Builder, list []memory.Suggestion, commandLabel string) {
	for i, s := range list {
		fmt.Fprintf(b, "  %d. %s\n", i+1, model.EscapeControl(s.Name))
		for _, reason := range s.Reasons {
			fmt.Fprintf(b, "       %s\n", model.EscapeControl(reason))
		}
		if s.Command != "" && commandLabel != "" {
			fmt.Fprintf(b, "       %s: %s\n", commandLabel, s.Command)
		}
	}
}

func pressureLabel(p memory.Pressure) string {
	switch p {
	case memory.PressureNormal:
		return "normal（正常）"
	case memory.PressureWarning:
		return "warning（警告）"
	case memory.PressureCritical:
		return "critical（深刻）"
	}
	return "不明"
}
