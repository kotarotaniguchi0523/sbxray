// Package rules_test keeps the rules of AGENTS.md that no generated text can
// keep: what the shipped code may call, and what tracked files may contain.
package rules_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// allowedCalls is everything the shipped code may use from the packages that
// can change the machine. sbxray only reads, so nothing here writes, deletes,
// or starts a process, except the one runner of sbx, which has an allowlist
// of its own (internal/live/commands.go). `generate` never extends this map:
// adding a line is a decision for a person.
var allowedCalls = map[string][]string{
	"os": {"Args", "Exit", "Getenv", "Getwd", "UserHomeDir", "Stdin", "Stdout", "Stderr",
		"Open", "ReadDir", "ReadFile", "Stat", "Lstat"},
	"syscall":               {"Stat_t"},
	"golang.org/x/sys/unix": {"Stat_t", "Statfs", "Statfs_t", "Stat", "SysctlRaw", "SysctlUint32", "SysctlUint64"},
}

// onlyIn names the files that may import a package at all.
var onlyIn = map[string][]string{
	"os/exec":               {"internal/live/runner.go"},
	"syscall":               {"internal/disk/measure_linux.go"},
	"golang.org/x/sys/unix": {"internal/disk/measure_linux.go", "internal/memory/host_darwin.go"},
}

var forbiddenImports = []string{"C", "io/ioutil", "net", "net/http", "net/rpc", "net/smtp", "plugin", "unsafe"}

func TestShippedCodeOnlyReads(t *testing.T) {
	t.Parallel()
	checked := 0
	for _, file := range shipped(t) {
		checked++
		for _, problem := range callProblems(file, parse(t, file, read(t, file))) {
			t.Error(problem)
		}
	}
	if checked < 20 {
		t.Errorf("checked only %d files", checked)
	}
	for name, src := range map[string]string{
		"delete":      `import "os"; var _ = os.RemoveAll`,
		"renamed":     `import o "os"; var _ = o.WriteFile`,
		"dot import":  `import . "os"; var _ = Remove`,
		"exec":        `import "os/exec"; var _ = exec.Command`,
		"network":     `import "net/http"; var _ = http.Get`,
		"system call": `import "syscall"; var _ = syscall.Unlink`,
	} {
		if len(callProblems("x.go", parse(t, "x.go", "package x; "+src))) == 0 {
			t.Errorf("%s: not detected", name)
		}
	}
}

func callProblems(file string, f *ast.File) []string {
	var out []string
	names := map[string]string{}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		name := path.Base(p)
		if im.Name != nil {
			name = im.Name.Name
		}
		names[name] = p
		files, limited := onlyIn[p]
		switch {
		case slices.Contains(forbiddenImports, p), limited && !slices.Contains(files, file):
			out = append(out, file+" may not import "+p)
		case name == "." || name == "_" && p != "embed":
			out = append(out, file+" hides what it uses from "+p)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := s.X.(*ast.Ident); ok {
				if list, limited := allowedCalls[names[x.Name]]; limited && !slices.Contains(list, s.Sel.Name) {
					out = append(out, file+" uses "+names[x.Name]+"."+s.Sel.Name+", which allowedCalls does not list")
				}
			}
		}
		return true
	})
	return out
}

// sbx prints secret values next to their names. encoding/json matches field
// names without regard to case, so no struct may have such a field, and
// nothing may be decoded into a shape that keeps unknown fields.
func TestSecretValuesAreNeverDecoded(t *testing.T) {
	t.Parallel()
	for _, file := range shipped(t) {
		if path.Dir(file) == "internal/live" {
			for _, problem := range secretProblems(file, parse(t, file, read(t, file))) {
				t.Error(problem)
			}
		}
	}
	for _, src := range []string{
		"type a struct { X string `json:\"secret\"` }", "type a struct { Secret string }",
		"var a map[string]any", "type a struct { X any }", "type a struct { X json.RawMessage }",
	} {
		if len(secretProblems("x.go", parse(t, "x.go", "package x; "+src))) == 0 {
			t.Errorf("%s: not detected", src)
		}
	}
}

func secretProblems(file string, f *ast.File) []string {
	var out []string
	opaque := func(e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.Ident:
			return e.Name == "any"
		case *ast.InterfaceType:
			return len(e.Methods.List) == 0
		case *ast.SelectorExpr:
			return e.Sel.Name == "RawMessage"
		}
		return false
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.MapType:
			if opaque(n.Value) {
				out = append(out, file+" keeps unknown JSON fields in a map")
			}
		case *ast.StructType:
			for _, field := range n.Fields.List {
				names := []string{}
				for _, id := range field.Names {
					names = append(names, id.Name)
				}
				if field.Tag != nil {
					raw, _ := strconv.Unquote(field.Tag.Value)
					if name, _, _ := strings.Cut(reflect.StructTag(raw).Get("json"), ","); name != "" {
						names = []string{name}
					}
				}
				if opaque(field.Type) || slices.ContainsFunc(names, func(s string) bool { return strings.EqualFold(s, "secret") }) {
					out = append(out, file+" has a field that can hold a secret value: "+strings.Join(names, ", "))
				}
			}
		}
		return true
	})
	return out
}

// CLI output is English and its JSON keeps <redacted> readable.
func TestCLIOutputConventions(t *testing.T) {
	t.Parallel()
	for _, file := range shipped(t) {
		f := parse(t, file, read(t, file))
		for _, problem := range jsonProblems(file, f) {
			t.Error(problem)
		}
		if strings.HasPrefix(file, "cmd/") {
			for _, problem := range languageProblems(file, f) {
				t.Error(problem)
			}
		}
	}
	if len(jsonProblems("x.go", parse(t, "x.go", `package x; func f() { json.NewEncoder(w).Encode(1) }`))) == 0 ||
		len(jsonProblems("x.go", parse(t, "x.go", `package x; func f() { json.Marshal(1) }`))) == 0 {
		t.Error("escaped JSON: not detected")
	}
	if len(languageProblems("x.go", parse(t, "x.go", `package x; func f() { print("エラー") }`))) == 0 {
		t.Error("Japanese CLI output: not detected")
	}
}

func jsonProblems(file string, f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		used := map[string]bool{}
		ast.Inspect(d, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				used[s.Sel.Name] = true
			}
			return true
		})
		if used["NewEncoder"] && !used["SetEscapeHTML"] {
			out = append(out, file+" encodes JSON without SetEscapeHTML(false)")
		}
		// ForTerminal marshals only to copy a plan.
		if (used["Marshal"] || used["MarshalIndent"]) && file != "internal/render/model/terminal.go" {
			out = append(out, file+" uses json.Marshal, which escapes <redacted>; use an encoder")
		}
	}
	return out
}

var japanese = regexp.MustCompile(`[\p{Hiragana}\p{Katakana}\p{Han}]`)

// languageProblems finds Japanese the CLI could print. The Japanese half of
// a bilingual declaration is for the documents, and liveTarget is TUI state.
func languageProblems(file string, f *ast.File) []string {
	var out []string
	report := func(e ast.Node) {
		if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING && japanese.MatchString(l.Value) {
			out = append(out, file+" could print Japanese on the CLI: "+l.Value)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			return n.Name.Name != "liveTarget"
		case *ast.IfStmt:
			id, ok := n.Cond.(*ast.Ident)
			return !ok || id.Name != "ja"
		case *ast.KeyValueExpr:
			id, ok := n.Key.(*ast.Ident)
			return !ok || id.Name != "Ja" && id.Name != "ja"
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "pick" || id.Name == "boolean") {
				for _, a := range n.Args[:len(n.Args)-1] {
					report(a)
				}
				return false
			}
		case *ast.BasicLit:
			report(n)
		}
		return true
	})
	return out
}

func parse(t *testing.T, name, src string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// shipped are the Go files of the binary.
func shipped(t *testing.T) []string {
	return slices.DeleteFunc(tracked(t), func(f string) bool {
		return !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") || strings.HasPrefix(f, "e2e/")
	})
}
