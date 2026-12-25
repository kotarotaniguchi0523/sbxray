package main

import (
	"fmt"
	"slices"
	"strings"
)

// The command-line contract. Every flag, command, and exit code is declared
// once, here or beside the command that takes it. Parsing, help, `sbxray
// describe`, and the generated blocks of the READMEs and skills
// (`mise run generate`) all read these declarations.

//declscope:shared // every command declares its flags with it
type flagSpec struct {
	Name string `json:"name"`
	// AliasOf names the flag this one is a short form of.
	AliasOf string `json:"aliasOf,omitempty"`
	Type    string `json:"type"`
	// Value is the placeholder of the value a string flag takes.
	Value       string   `json:"value,omitempty"`
	Repeatable  bool     `json:"repeatable"`
	Default     any      `json:"default"`
	Values      []string `json:"values,omitempty"`
	Description string   `json:"description"`
	// Ja is the description in README.ja.md.
	Ja string `json:"-"`
	// Group is the help section of a top-level flag.
	Group string `json:"-"`
}

//declscope:shared // describe.go publishes it, usage.go prints it
type commandSpec struct {
	Name        string        `json:"name"`
	Usage       string        `json:"usage"`
	Description string        `json:"description"`
	Subcommands []commandSpec `json:"subcommands,omitempty"`
	// Flags are those a command takes itself; the top-level flags do not
	// apply to it.
	Flags []flagSpec `json:"flags,omitempty"`
	// Ja is the description in README.ja.md.
	Ja string `json:"-"`
}

// The help sections of the top-level flags, in order.
//
//declscope:shared // usage.go prints the flags under them
var flagGroups = []string{"Output & mode flags", "sbx env create compatible flags", "General flags"}

//declscope:shared // Argument validation and discovery share threshold values.
var failOnValues = []string{"none", "warning", "error", "critical", "high", "medium", "low"}

// flags are the top-level flags.
//
//declscope:shared // main.go parses them, describe.go and usage.go publish them
var flags = slices.Concat(
	inGroup(flagGroups[0],
		boolean("--json", `Emit schemaVersion "1" JSON IR (strictly redacted)`, "`schemaVersion` \"1\" の JSON IR を出力（値を厳しく伏せる）"),
		boolean("--text", "Emit plain text (default when not on a TTY)", "テキストで出力（端末でないときの既定）"),
		boolean("--redact", "Apply strict redaction to the TUI and --text too", "TUI と `--text` でも値を厳しく伏せる"),
		flagSpec{Name: "--fail-on", Type: "string", Value: "LEVEL", Default: "none", Values: failOnValues, Description: "Exit 1 when this level is reached", Ja: "この基準に達したら終了コード 1"},
		boolean("--live", "Compare with existing sbx sandboxes (read-only)", "既存の sandbox と比較（読み取り専用）"),
		boolean("--offline", "Never run sbx (default for explicit paths, --text, and --json)", "`sbx` を実行しない（パスの指定・`--text`・`--json` のときの既定）"),
	),
	inGroup(flagGroups[1],
		flagSpec{Name: "--env-arg", Type: "string", Value: "NAME=VALUE", Repeatable: true, Description: "Environment argument; wins over files", Ja: "環境引数。ファイルより優先"},
		flagSpec{Name: "--env-args-file", Type: "string", Value: "FILE", Repeatable: true, Description: "Environment arguments as NAME=VALUE lines; later files win", Ja: "`NAME=VALUE` の行を並べた環境引数のファイル。後ろのファイルが優先"},
		flagSpec{Name: "--kit-arg", Type: "string", Value: "[KIT.]NAME=VALUE", Repeatable: true, Description: "Override a kit argument", Ja: "kit 引数の上書き"},
		flagSpec{Name: "--kit-args-file", Type: "string", Value: "FILE", Repeatable: true, Description: "Kit arguments as lines of a file", Ja: "kit 引数の行を並べたファイル"},
		flagSpec{Name: "--name", Type: "string", Value: "NAME", Description: "Override the sandbox name", Ja: "sandbox の名前の上書き"},
		flagSpec{Name: "--clone", Type: "boolean", Description: "Override workspace.clone", Ja: "`workspace.clone` の上書き"},
		boolean("--skip-host-commands", "Treat lifecycle and local MCP commands as skipped", "ライフサイクルとローカル MCP のコマンドを実行しないものとして扱う"),
		boolean("--cloud", "Validate for sbx --cloud", "`sbx --cloud` の制約で検証"),
		flagSpec{Name: "--ttl", Type: "string", Value: "DURATION", Description: "Cloud expiration (with --cloud)", Ja: "クラウドでの有効期限（`--cloud` と使う）"},
		flagSpec{Name: "--on-timeout", Type: "string", Value: "ACTION", Values: []string{"stop", "restart", "delete"}, Description: "Cloud expiration action (with --cloud)", Ja: "有効期限が切れたときの動作（`--cloud` と使う）"},
	),
	inGroup(flagGroups[2], append([]flagSpec{
		boolean("--version", "Print version, IR schema, and target sbx version", "バージョン・IR スキーマ・対象の `sbx` を表示"),
	}, helpFlags...)...),
)

//declscope:shared // every command takes them
var helpFlags = []flagSpec{
	boolean("--help", "Show this help", "ヘルプを表示"),
	{Name: "-h", AliasOf: "--help", Type: "boolean", Default: false, Description: "Show this help", Ja: "ヘルプを表示"},
}

//declscope:shared // describe.go publishes them, usage.go and main.go look topics up
var commands = []commandSpec{
	{Name: "help", Usage: "sbxray help [command]", Description: "Show the help of sbxray or one command", Ja: "全体か 1 つのコマンドのヘルプを表示"},
	{Name: "describe", Usage: "sbxray describe [command] [--json]", Description: "Print the CLI contract as JSON", Ja: "コマンドとフラグの仕様を JSON で表示", Flags: describeFlags},
	{Name: "skills", Usage: "sbxray skills [list|get]", Description: "Read the agent guides embedded in this binary", Subcommands: []commandSpec{
		{Name: "list", Usage: "sbxray skills [list] [--json]", Description: "List the built-in agent guides", Ja: "内蔵スキルの一覧を表示", Flags: skillsListFlags},
		{Name: "get", Usage: "sbxray skills get <name> [--full]", Description: "Print a built-in agent guide", Ja: "内蔵スキルを表示", Flags: skillsGetFlags},
	}},
	{Name: "memory", Usage: "sbxray memory diagnose [flags]", Description: "Diagnose memory pressure across sandboxes (read-only)", Subcommands: []commandSpec{
		{Name: "diagnose", Usage: "sbxray memory diagnose [flags]", Description: "Diagnose memory pressure across sandboxes (read-only)", Ja: "複数の sandbox のメモリの逼迫を診断（読み取り専用）", Flags: memoryFlags},
	}},
	{Name: "disk", Usage: "sbxray disk diagnose [flags]", Description: "Diagnose how full a sandbox's own disks are (read-only)", Subcommands: []commandSpec{
		{Name: "diagnose", Usage: "sbxray disk diagnose [flags]", Description: "Diagnose how full a sandbox's own disks are (read-only)", Ja: "sandbox 自身のディスクの逼迫を診断（読み取り専用）", Flags: diskFlags},
	}},
}

// Exit codes.
//
//declscope:shared // skills.go returns the same CLI exit codes.
const (
	exitOK    = 0
	exitUsage = 2
)

//declscope:shared // main.go returns it when --fail-on is reached
const exitThreshold = 1

//declscope:shared // describe.go and usage.go explain them
var exitCodes = []struct {
	code   int
	en, ja string
}{
	{code: exitOK, en: "ok", ja: "正常"},
	{code: exitThreshold, en: "--fail-on threshold reached", ja: "`--fail-on` の基準に到達"},
	{code: exitUsage, en: "usage or parse error", ja: "引数の誤りか解析の失敗"},
}

//declscope:shared // memory.go, disk.go, describe.go, and skills.go declare flags with it
func boolean(name, description, ja string) flagSpec {
	return flagSpec{Name: name, Type: "boolean", Default: false, Description: description, Ja: ja}
}

func inGroup(group string, list ...flagSpec) []flagSpec {
	out := slices.Clone(list)
	for i := range out {
		out[i].Group = group
	}
	return out
}

//declscope:shared // usage.go merges the flags of subcommands with it
func findFlag(list []flagSpec, name string) (flagSpec, bool) {
	for _, f := range list {
		if f.Name == name {
			if f.AliasOf != "" {
				return findFlag(list, f.AliasOf)
			}
			return f, true
		}
	}
	return flagSpec{}, false
}

//declscope:shared // skills.go suggests flags in its errors
func flagNames(list []flagSpec) []string {
	var names []string
	for _, f := range list {
		if f.AliasOf == "" {
			names = append(names, f.Name)
		}
	}
	return names
}

//declscope:shared // main.go and describe.go suggest commands in their errors
func commandNames() []string {
	var names []string
	for _, c := range commands {
		names = append(names, c.Name)
	}
	return names
}

// parsedFlags holds the arguments of one command. Its methods panic on a
// flag the command does not declare, so no code can depend on a flag that
// help and the documents do not know.
//
//declscope:shared // every command reads its arguments from it
type parsedFlags struct {
	args []string
	//declscope:private
	list []flagSpec
	//declscope:private
	values map[string][]string
}

//declscope:shared // every command parses its arguments with it
func parseFlags(list []flagSpec, args []string, next string) (parsedFlags, *cliError) {
	p := parsedFlags{list: list, values: map[string][]string{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			p.args = append(p.args, args[i+1:]...)
			break
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			p.args = append(p.args, a)
			continue
		}
		name, val, assigned := strings.Cut(a, "=")
		f, ok := findFlag(list, name)
		if !ok {
			return p, problem("unknown_flag", "unknown flag "+name, next, name, flagNames(list))
		}
		switch {
		case f.Type == "string" && !assigned:
			if i+1 >= len(args) {
				return p, problem("usage", "flag "+f.Name+" needs a value", next, "", nil)
			}
			i++
			val = args[i]
		case f.Type == "boolean" && !assigned:
			val = "true"
		case f.Type == "boolean":
			switch strings.ToLower(val) {
			case "true", "1":
				val = "true"
			case "false", "0":
				val = "false"
			default:
				return p, problem("usage", "flag "+f.Name+" expects true or false", next, "", nil)
			}
		}
		p.values[f.Name] = append(p.values[f.Name], val)
	}
	return p, nil
}

// all is every value given to a flag, in order.
//
//declscope:shared // main.go reads repeatable flags
func (p parsedFlags) all(name string) []string {
	if _, ok := findFlag(p.list, name); !ok {
		panic(fmt.Sprintf("flag %s is read but not declared", name))
	}
	return p.values[name]
}

// last is the value that wins, and whether the flag was given.
//
//declscope:shared // main.go and disk.go read flags that take a value
func (p parsedFlags) last(name string) (string, bool) {
	all := p.all(name)
	if len(all) == 0 {
		return "", false
	}
	return all[len(all)-1], true
}

//declscope:shared // every command reads its boolean flags with it
func (p parsedFlags) on(name string) bool {
	val, _ := p.last(name)
	return val == "true"
}

// wantsJSON reports whether --json is set, also when args do not parse.
//
//declscope:shared // every command answers a usage error in JSON the same way
func wantsJSON(list []flagSpec, args []string) bool {
	enabled := false
	for i := 0; i < len(args); i++ {
		name, value, assigned := strings.Cut(args[i], "=")
		if name == "--" {
			break
		}
		if f, _ := findFlag(list, name); f.Type == "string" && !assigned {
			i++
		} else if name == "--json" {
			enabled = !assigned || strings.EqualFold(value, "true") || value == "1"
		}
	}
	return enabled
}
