package main

import (
	"fmt"
	"strings"
)

type example struct {
	// en and ja are the comment above the command, in English and for README.ja.md.
	en, ja string
	// command may span lines; help has 78 columns for each.
	command string
}

// examples are written once per command and shown in its help and wherever a
// document embeds ::examples{command="…"}. "help" is sbxray itself.
//
//declscope:shared(test) // docs_test.go wants every topic in the READMEs
var examples = map[string][]example{
	"help": {
		{en: "Interactive TUI (finds ./sbxenv.yaml, ~/.sbxenv.yaml, and live sandboxes)",
			ja:      "対話 TUI（./sbxenv.yaml、~/.sbxenv.yaml、稼働中の sandbox を自動で探す）",
			command: "sbxray"},
		{en: "Layer several files (the rightmost wins)",
			ja:      "複数のファイルを重ねる（右が優先）",
			command: "sbxray base.sbxenv.yaml local.sbxenv.yaml --env-arg workspace=./app"},
		{en: "CI gate: exit 1 on any warning or error",
			ja:      "CI ゲート：警告かエラーがあれば終了コード 1",
			command: "sbxray . --text --fail-on=warning"},
		{en: "Strictly redacted JSON",
			ja:      "値を厳しく伏せた JSON",
			command: "sbxray . --json > plan.json"},
		{en: "The same, with read-only drift against live sandboxes",
			ja:      "稼働中の sandbox とのズレも含める（読み取り専用）",
			command: "sbxray . --json --live"},
	},
	"describe": {
		{en: "The CLI contract as JSON",
			ja:      "コマンドとフラグの仕様を JSON で表示",
			command: "sbxray describe"},
	},
	"skills": {
		{en: "List the built-in guides",
			ja:      "内蔵スキルの一覧を表示",
			command: "sbxray skills list --json"},
		{en: "The core agent workflow and JSON output guide",
			ja:      "エージェント向けの基本ワークフローと JSON の読み方",
			command: "sbxray skills get core"},
		{en: "The same, with the full flag reference",
			ja:      "全フラグのリファレンスも含める",
			command: "sbxray skills get core --full"},
	},
	"memory": {
		{en: "Environment files here and the host only (sbx is not run)",
			ja:      "作業フォルダの宣言ファイルとホストだけを見る（sbx は実行しない）",
			command: "sbxray memory diagnose"},
		{en: "Also read existing sandboxes (runs only sbx ls)",
			ja:      "既存の sandbox も読む（sbx ls だけを実行）",
			command: "sbxray memory diagnose --live"},
		{en: "Strictly redacted JSON",
			ja:      "値を厳しく伏せた JSON",
			command: "sbxray memory diagnose --json --live"},
	},
	"disk": {
		{en: "Inside the sandbox: measure it",
			ja:      "sandbox の中で測る",
			command: "sbxray disk diagnose"},
		{en: "On the host: snapshot it (sbx exec starts a stopped sandbox), then read that",
			ja: "ホストで見る：スナップショットを自分で取り（停止中の sandbox は sbx exec で起動する）、それを読む",
			command: `sbx exec <sandbox-name> sh -c 'export LC_ALL=C
  df -PkT / /var/lib/docker; df -PiT / /var/lib/docker' > df.txt
sbxray disk diagnose --snapshot df.txt`},
	},
}

// exampleHelp is the examples section of a command's help.
//
//declscope:shared // usage.go puts it after the introduction
func exampleHelp(topic string) string {
	if len(examples[topic]) == 0 {
		return ""
	}
	out := "\nExamples:\n"
	for _, e := range examples[topic] {
		out += "  # " + e.en + "\n  " + strings.ReplaceAll(e.command, "\n", "\n  ") + "\n"
	}
	return out
}

//declscope:shared // components.go registers it
func examplesComponent(attrs map[string]string, ja bool) (string, error) {
	var parts []string
	for _, topic := range strings.Split(attrs["command"], ",") {
		if len(examples[topic]) == 0 {
			return "", fmt.Errorf("no examples for command %q", topic)
		}
		for _, e := range examples[topic] {
			parts = append(parts, "# "+pick(ja, e.en, e.ja)+"\n"+e.command+"\n")
		}
	}
	return "```sh\n" + strings.Join(parts, "\n") + "```\n", nil
}
