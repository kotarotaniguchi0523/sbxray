package live

import "slices"

// Command is one sbx command this tool may run.
type Command struct {
	Args []string
	// En and Ja say what is read from it, for the documents.
	En, Ja string
}

// Commands is the allowlist. ExecRunner refuses everything else, and the
// documents print this list, so it is the only place to change.
var Commands = []Command{
	{[]string{"ls"}, "Sandboxes with their agent, mounts, ports, and status", "sandbox の一覧（エージェント・マウント・ポート・状態）"},
	{[]string{"policy", "ls"}, "Network rules of a sandbox", "sandbox の通信ルール"},
	{[]string{"secret", "ls"}, "Names of the registered secrets, never their values", "登録済みシークレットの名前（値は読まない）"},
	{[]string{"mcp", "ls"}, "Registered MCP servers", "登録済みの MCP サーバー"},
}

// commandAllowed reports whether args is a listed command asked for JSON.
//
//declscope:shared // runner.go asks it before it runs sbx
func commandAllowed(args []string) bool {
	return slices.Contains(args, "--json") && slices.ContainsFunc(Commands, func(c Command) bool {
		return len(args) >= len(c.Args) && slices.Equal(args[:len(c.Args)], c.Args)
	})
}
