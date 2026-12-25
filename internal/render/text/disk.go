package text

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/kotarotaniguchi0523/sbxray/internal/disk"
	"github.com/kotarotaniguchi0523/sbxray/internal/memory"
	"github.com/kotarotaniguchi0523/sbxray/internal/render/model"
)

// WriteDisk renders a disk diagnosis, the guest's disks apart from the
// host's.
func WriteDisk(w io.Writer, r disk.Report) error {
	b := &strings.Builder{}
	fmt.Fprintln(b, "sbxray: ゲストのディスクの診断（読み取りだけ。何も消さず、sandbox も止めません）")

	section(b, "読み取り元")
	fmt.Fprintf(b, "  %s\n", sourceLabel(r.Source))
	at := "不明"
	if r.MeasuredAt != nil {
		at = r.MeasuredAt.Format(time.RFC3339)
	}
	fmt.Fprintf(b, "  測った時刻: %s\n", at)
	if r.Problem != "" {
		fmt.Fprintf(b, "  %s\n", r.Problem)
	}

	section(b, "ゲストのディスク（sandbox の中。大きさはホストの空きとは別に決まっています）")
	for _, f := range r.Filesystems {
		if f.Kind != disk.HostShared {
			filesystem(b, f)
		}
	}
	section(b, "ホストのディスク（共有しているフォルダから見えた値。ゲストの空きではありません）")
	for _, f := range r.Filesystems {
		if f.Kind == disk.HostShared {
			filesystem(b, f)
		}
	}

	section(b, "診断")
	if r.Status == "unknown" {
		fmt.Fprintln(b, "  ゲストのルートの容量が不明なため、逼迫しているかどうかは判断できません。")
	}
	for _, f := range r.Findings {
		fmt.Fprintf(b, "  %s %s\n", model.SeverityTag(f.Severity), f.Title)
		fmt.Fprintf(b, "       根拠: %s\n", f.Evidence)
	}

	section(b, "整理の候補（ルートにあり、作り直せるキャッシュだけ。sbxray は消しません）")
	if len(r.Candidates) == 0 {
		fmt.Fprintln(b, "  (候補はありません。測れていないものは出していません)")
	} else {
		fmt.Fprintln(b, "  ビルドやインストールが動いていないときに、自分で実行してください。")
		fmt.Fprintln(b, "  イメージに最初から入っていたファイルは、消しても空きが増えません。")
	}
	for i, c := range r.Candidates {
		size := "不明"
		if c.Bytes != nil {
			size = memory.FormatBytes(*c.Bytes)
			if c.Partial {
				size += " 以上（途中まで測った値）"
			}
		}
		fmt.Fprintf(b, "  %d. %s: %s\n", i+1, c.Label, size)
		fmt.Fprintf(b, "       手動で消すなら: %s\n", c.Command)
		fmt.Fprintf(b, "       %s\n", c.Caution)
		fmt.Fprintf(b, "       出典: %s\n", c.Source)
	}

	section(b, "空きを作るために消してはいけないもの")
	for _, p := range r.Protected {
		fmt.Fprintf(b, "  - %s\n", p)
	}
	section(b, "使用量を確かめるコマンド（sbxray は実行しません）")
	for _, c := range r.Checks {
		fmt.Fprintf(b, "  %s（%s）\n", c.Command, c.Purpose)
	}
	section(b, "この診断の制限")
	for _, n := range r.Notes {
		fmt.Fprintf(b, "  - %s\n", n)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func filesystem(b *strings.Builder, f disk.Filesystem) {
	fmt.Fprintf(b, "  %s\n", f.Label)
	if a := f.Bytes; a != nil {
		fmt.Fprintf(b, "       容量 %s・使用 %s・空き %s・使用率 %d%%\n", memory.FormatBytes(a.Total), memory.FormatBytes(a.Used), memory.FormatBytes(a.Available), a.UsedPercent)
	} else {
		fmt.Fprintln(b, "       容量・空き・使用率: 不明")
	}
	if a := f.Inodes; a != nil {
		fmt.Fprintf(b, "       inode 全体 %d・使用 %d・残り %d・使用率 %d%%\n", a.Total, a.Used, a.Available, a.UsedPercent)
	} else {
		fmt.Fprintln(b, "       inode: 不明")
	}
}

func sourceLabel(s string) string {
	switch s {
	case "guest":
		return "この sandbox の中で測った値（statfs）"
	case "snapshot-json":
		return "スナップショット（sbxray disk diagnose --json の出力）"
	case "snapshot-df":
		return "スナップショット（df の出力）"
	}
	return "なし"
}
