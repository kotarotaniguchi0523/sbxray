package main

import (
	"fmt"
	"io"
	"strconv"

	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

//declscope:shared // contract.go publishes them
var describeFlags = append([]flagSpec{boolean("--json", "Emit JSON (always the case; also for errors)", "JSON で出力（常に JSON。エラーも JSON にする）")}, helpFlags...)

// jsonOutputFields explains the top level of the --json document.
var jsonOutputFields = map[string]string{
	"meta":        "Schema, redaction and sources",
	"invocation":  "Resolved options",
	"summary":     "Boundary and diagnostic counts",
	"diagnostics": "Analysis findings",
	"items":       "Effective settings and provenance",
	"boundaries":  "IDs of the items at each security boundary",
	"coverage":    "Limits of static analysis",
	"live":        "Optional live comparison",
}

//declscope:shared // main dispatches the describe command.
func runDescribe(args []string, stdout, stderr io.Writer) int {
	jsonMode := wantsJSON(describeFlags, args)
	p, bad := parseFlags(describeFlags, args, "sbxray describe --help")
	if bad != nil {
		return report(stderr, jsonMode, bad)
	}
	if p.on("--help") {
		fmt.Fprint(stdout, helpText("describe"))
		return exitOK
	}
	topics := p.args
	codes := map[string]string{}
	for _, e := range exitCodes {
		codes[strconv.Itoa(e.code)] = e.en
	}
	var result any
	switch len(topics) {
	case 0:
		result = map[string]any{
			"name": "sbxray", "version": version,
			"schemaVersion": sbxenv.SchemaVersion, "targetSbxVersion": sbxenv.TargetSbxVersion,
			"exitCodes": codes,
			"commands":  commands, "flags": flags,
			"jsonOutputFields": jsonOutputFields,
		}
	case 1:
		for _, c := range commands {
			if c.Name == topics[0] {
				result = c
			}
		}
		if result == nil {
			return report(stderr, jsonMode, problem("unknown_command", fmt.Sprintf("unknown command %q", topics[0]), "sbxray describe", topics[0], commandNames()))
		}
	default:
		return report(stderr, jsonMode, problem("usage", "expected at most one command", "sbxray describe", "", nil))
	}
	return writeJSON(stdout, stderr, jsonMode, result)
}
