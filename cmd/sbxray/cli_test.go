package main_test

// Black-box tests: the real binary is built once and executed as a
// subprocess. Every case gets its own HOME, working directory, and a
// minimal environment, so cases cannot influence each other.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "sbxray-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "sbxray")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build failed: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// sandbox is one isolated invocation environment.
type sandbox struct {
	home, work string
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	home := t.TempDir()
	work := filepath.Join(home, "proj")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	return sandbox{home: home, work: work}
}

func (s sandbox) write(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(s.work, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type result struct {
	code           int
	stdout, stderr string
}

func (s sandbox) run(t *testing.T, args ...string) result {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = s.work
	cmd.Env = []string{"HOME=" + s.home, "USERPROFILE=" + s.home, "PATH=" + os.Getenv("PATH"), "TERM=dumb", "NO_COLOR=1"}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run: %v", err)
	}
	return result{code: code, stdout: out.String(), stderr: errb.String()}
}

func (r result) json(t *testing.T) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, r.stdout)
	}
	return v
}

const minimal = "schemaVersion: \"1\"\nagent: claude\n"

func TestExitCodesFollowFailOn(t *testing.T) {
	t.Parallel()
	const warn = minimal + "ports:\n  - {sandbox: 1, hostIP: 0.0.0.0}\n"
	const fail = minimal + "bogus: 1\n"
	const rwWorkspace = minimal + "workspace: .\n"
	cases := []struct {
		name string
		file string
		args []string
		want int
	}{
		{"clean file, default", minimal, nil, 0},
		{"clean file, fail on warning", minimal, []string{"--fail-on=warning"}, 0},
		{"warning, fail on warning", warn, []string{"--fail-on", "warning"}, 1},
		{"warning, fail on error", warn, []string{"--fail-on", "error"}, 0},
		{"error, fail on error", fail, []string{"--fail-on=error"}, 1},
		{"error, fail on warning", fail, []string{"--fail-on=warning"}, 1},
		{"error, fail on none", fail, []string{"--fail-on=none"}, 0},
		// The risk scale of the Risk view.
		{"clean file, fail on low", minimal, []string{"--fail-on=low"}, 0},
		{"rw workspace (medium), fail on medium", rwWorkspace, []string{"--fail-on=medium"}, 1},
		{"rw workspace (medium), fail on high", rwWorkspace, []string{"--fail-on=high"}, 0},
		{"warning (high), fail on high", warn, []string{"--fail-on=high"}, 1},
		{"warning (high), fail on critical", warn, []string{"--fail-on=critical"}, 0},
		{"error (critical), fail on critical", fail, []string{"--fail-on=critical"}, 1},
		// A remote kit is an analysis gap, not a finding.
		{"coverage gap only, fail on low", minimal + "kits:\n  - ghcr.io/example/kit:1\n", []string{"--fail-on=low"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			s := newSandbox(t)
			s.write(t, "sbxenv.yaml", tc.file)

			// Act
			r := s.run(t, append([]string{"--text"}, tc.args...)...)

			// Assert
			if r.code != tc.want {
				t.Errorf("exit %d, want %d\nstderr: %s", r.code, tc.want, r.stderr)
			}
		})
	}
}

func TestUsageAndParseErrorsExitTwo(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		file string
		args []string
		msg  string
	}{
		{"unknown flag", minimal, []string{"--nope"}, "unknown flag"},
		{"bad fail-on", minimal, []string{"--fail-on=sometimes"}, "--fail-on"},
		{"text and json", minimal, []string{"--text", "--json"}, "cannot be combined"},
		{"missing value", minimal, []string{"--env-arg"}, "needs a value"},
		{"missing file", minimal, []string{"nope.yaml"}, "nope.yaml"},
		{"two documents", "a: 1\n---\nb: 2\n", nil, "multiple YAML documents"},
		{"no environment file", "", nil, "no environment file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			s := newSandbox(t)
			if tc.file != "" {
				s.write(t, "sbxenv.yaml", tc.file)
			}

			// Act
			r := s.run(t, tc.args...)

			// Assert
			if r.code != 2 {
				t.Errorf("exit %d, want 2", r.code)
			}
			if !strings.Contains(r.stderr, tc.msg) {
				t.Errorf("stderr %q should mention %q", r.stderr, tc.msg)
			}
			if !strings.Contains(r.stderr, "sbxray skills get core") {
				t.Errorf("stderr %q should guide coding agents to embedded skills", r.stderr)
			}
		})
	}
}

func TestNonTTYDefaultsToText(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", minimal+"env:\n  A: b\n")

	// Act
	r := s.run(t)

	// Assert
	if r.code != 0 || !strings.Contains(r.stdout, "宣言の静的解析") || !strings.Contains(r.stdout, "env.A = b") {
		t.Errorf("exit %d\n%s", r.code, r.stdout)
	}
	if strings.Contains(r.stdout, "\x1b[") {
		t.Error("text output must not contain escape sequences")
	}
}

func TestJSONIsStrictlyRedactedAndCarriesInvocation(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", minimal+"args:\n  x:\n    default: a\nenv:\n  X: ${{ env.args.x }}\n  TOKEN: PSEUDOSECRET01\n")
	s.write(t, "x.args", "x=PSEUDOSECRET02\n")

	// Act
	r := s.run(t, "--json", "--env-args-file", "x.args", "--env-arg=x=PSEUDOSECRET03", "--name", "n1", "--clone=false", "--skip-host-commands", ".")

	// Assert
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	for _, secret := range []string{"PSEUDOSECRET01", "PSEUDOSECRET02", "PSEUDOSECRET03", s.home} {
		if strings.Contains(r.stdout, secret) {
			t.Errorf("--json leaks %q", secret)
		}
	}
	v := r.json(t)
	meta := v["meta"].(map[string]any)
	if meta["schemaVersion"] != "1" || meta["redaction"] != "strict" {
		t.Errorf("meta = %v", meta)
	}
	inv := v["invocation"].(map[string]any)
	if inv["name"] != "n1" || inv["clone"] != false || inv["skipHostCommands"] != true || inv["projectDir"] != "<redacted>" {
		t.Errorf("invocation = %v", inv)
	}
}

func TestStrictErrorsNameOnlyTheFile(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)

	// Act
	r := s.run(t, "--json", "private/nope.yaml")

	// Assert
	if r.code == 0 || strings.Contains(r.stderr, "private") || !strings.Contains(r.stderr, "<redacted>/nope.yaml") {
		t.Errorf("exit %d, stderr %q", r.code, r.stderr)
	}
}

func TestJSONOutputIsByteStable(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", minimal+"env:\n  B: 1\n  A: 2\nports:\n  - {sandbox: 2}\n  - {sandbox: 1}\n")

	// Act
	first := s.run(t, "--json")
	second := s.run(t, "--json")

	// Assert
	if first.stdout != second.stdout {
		t.Error("two runs on the same input produced different JSON")
	}
	var ids []string
	for _, it := range first.json(t)["items"].([]any) {
		ids = append(ids, it.(map[string]any)["id"].(string))
	}
	joined := strings.Join(ids, ",")
	if !strings.Contains(joined, "env.A,env.B") || !strings.Contains(joined, "ports[1/tcp4],ports[2/tcp4]") {
		t.Errorf("items are not sorted within sections: %s", joined)
	}
}

func TestRedactFlagAppliesToText(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", minimal+"env:\n  TOKEN: PSEUDOSECRET04\n")

	// Act
	plain := s.run(t, "--text")
	redacted := s.run(t, "--text", "--redact")

	// Assert
	if !strings.Contains(plain.stdout, "PSEUDOSECRET04") {
		t.Error("without --redact the local text view shows values")
	}
	if strings.Contains(redacted.stdout, "PSEUDOSECRET04") {
		t.Error("--redact must hide values in text output")
	}
}

func TestDefaultsMergeUserFileUnderProjectFile(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	if err := os.WriteFile(filepath.Join(s.home, ".sbxenv.yaml"), []byte(minimal+"env:\n  FROM_HOME: \"1\"\n  SHARED: home\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.write(t, "sbxenv.yaml", "env:\n  SHARED: project\n")

	// Act
	implicit := s.run(t, "--text")
	explicit := s.run(t, "--text", ".")

	// Assert
	if !strings.Contains(implicit.stdout, "env.FROM_HOME = 1") || !strings.Contains(implicit.stdout, "env.SHARED = project") {
		t.Errorf("without a path, ~/.sbxenv.yaml is merged under the project file:\n%s", implicit.stdout)
	}
	if strings.Contains(explicit.stdout, "FROM_HOME") {
		t.Error("an explicit path skips ~/.sbxenv.yaml")
	}
}

func TestShippedExampleResolvesEndToEnd(t *testing.T) {
	t.Parallel()
	// Arrange
	example, err := filepath.Abs("../../testdata/layered")
	if err != nil {
		t.Fatal(err)
	}
	s := newSandbox(t)

	// Act
	r := s.run(t, "--json",
		filepath.Join(example, "base.sbxenv.yaml"), filepath.Join(example, "local.sbxenv.yaml"),
		"--env-args-file", filepath.Join(example, "prod.args"), "--env-arg", "channel=stable")

	// Assert
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	v := r.json(t)
	codes := map[string]bool{}
	for _, d := range v["diagnostics"].([]any) {
		codes[d.(map[string]any)["code"].(string)] = true
	}
	for _, want := range []string{"ENV_ARG_INEFFECTIVE", "HOST_MOUNT_SHARED", "PORT_ALL_INTERFACES", "PULL_ALWAYS_DEV", "SSH_AGENT_UNRESTRICTED", "BINDING_DOMAIN_MISSING"} {
		if !codes[want] {
			t.Errorf("example should report %s; got %v", want, codes)
		}
	}
	summary := v["summary"].(map[string]any)
	if summary["egressAllows"].(float64) != 3 || summary["hostExec"].(float64) != 2 {
		t.Errorf("summary = %v", summary)
	}
}

func TestHelpAndVersion(t *testing.T) {
	t.Parallel()
	cases := map[string]string{"--help": "Usage: sbxray", "-h": "Usage: sbxray", "--version": "targets sbx v"}
	for flag, want := range cases {
		t.Run(flag, func(t *testing.T) {
			t.Parallel()
			// Arrange
			s := newSandbox(t)

			// Act
			r := s.run(t, flag)

			// Assert
			if r.code != 0 || !strings.Contains(r.stdout, want) {
				t.Errorf("exit %d, stdout %q", r.code, r.stdout)
			}
		})
	}
}

func TestHomeIsShortenedWhenHomeIsASymlink(t *testing.T) {
	t.Parallel()
	// Arrange: HOME points at a symlink and the working directory is the
	// resolved path, as with /var -> /private/var on macOS.
	real := newSandbox(t)
	link := filepath.Join(t.TempDir(), "home-link")
	if err := os.Symlink(real.home, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	real.write(t, "sbxenv.yaml", minimal)
	s := sandbox{home: link, work: real.work}

	// Act: --text shortens $HOME (--json hides host paths altogether).
	r := s.run(t, "--text")

	// Assert
	if !strings.Contains(r.stdout, "~/proj/sbxenv.yaml") {
		t.Errorf("want the environment file as ~/proj/sbxenv.yaml:\n%s", r.stdout)
	}
	if strings.Contains(r.stdout, real.home) || strings.Contains(r.stdout, link) {
		t.Error("--text leaks the home directory through its other spelling")
	}
}

func TestTextOutputNeutralisesTerminalControlCharacters(t *testing.T) {
	t.Parallel()
	// Arrange: values that would clear the screen, retitle the window,
	// reorder text, and forge a provenance line.
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", minimal+"env:\n"+
		"  EVIL: \"ok\\e[2J\\e]0;pwned\\a\"\n"+
		"  BIDI: \"a\\u202Eb\"\n"+
		"  MULTI: |\n    line1\n    forged  ← fake/origin.yaml:1\n")

	// Act
	r := s.run(t, "--text")

	// Assert
	if strings.ContainsAny(r.stdout, "\x1b\x07‮") {
		t.Errorf("raw control characters reached the terminal: %q", r.stdout)
	}
	for _, line := range strings.Split(r.stdout, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "forged") {
			t.Errorf("a value started its own output line: %q", line)
		}
	}
	if !strings.Contains(r.stdout, `env.EVIL = ok\x1b[2J`) || !strings.Contains(r.stdout, `line1\nforged`) {
		t.Errorf("escaped forms should stay readable:\n%s", r.stdout)
	}
}

func TestDirectoryWithoutEnvFileNamesTheFileItLookedFor(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "kits/k/k.yaml", "x: 1\n")

	// Act
	r := s.run(t, "kits")

	// Assert
	if r.code != 2 || !strings.Contains(r.stderr, filepath.Join("kits", "sbxenv.yaml")) {
		t.Errorf("exit %d, stderr %q should name kits/sbxenv.yaml", r.code, r.stderr)
	}
}

// fakeSbx puts an "sbx" on PATH that records every call in calls.log and
// answers the read-only listings with a sandbox named web-app running
// codex. It returns the PATH to use and the log path.
func (s sandbox) fakeSbx(t *testing.T, replacements ...string) (path, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake sbx is a shell script")
	}
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	script := `#!/bin/sh
echo "$*" >> "` + log + `"
case "$*" in
  "ls --json --no-input") echo '[{"name":"web-app","id":"sbx_1","agent":"codex","status":"running","last_used_at":"","created_at":"","ports":[],"mounts":[],"workspaces":[]}]' ;;
  "policy ls web-app --json --no-input") echo '{"rules":[]}' ;;
  "secret ls --sandbox web-app --json --no-input") echo '{"secrets":[],"custom_secrets":[],"shadowed_services":[],"env_only_count":0}' ;;
  "mcp ls --json --no-input") echo '[]' ;;
  *) echo "unexpected: $*" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "sbx"), []byte(strings.NewReplacer(replacements...).Replace(script)), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir + string(os.PathListSeparator) + "/usr/bin:/bin", log
}

func (s sandbox) runPath(t *testing.T, path string, args ...string) result {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = s.work
	cmd.Env = []string{"HOME=" + s.home, "PATH=" + path, "TERM=dumb", "NO_COLOR=1"}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{code: code, stdout: out.String(), stderr: errb.String()}
}

const liveEnv = "schemaVersion: \"1\"\nname: web-app\nagent: claude\n"

func TestTextAndJSONStayOfflineWithoutLive(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"--text"}, {"--json"}, {"sbxenv.yaml"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			// Arrange
			s := newSandbox(t)
			s.write(t, "sbxenv.yaml", liveEnv)
			path, log := s.fakeSbx(t)

			// Act
			r := s.runPath(t, path, args...)

			// Assert
			if r.code != 0 {
				t.Fatalf("exit %d: %s", r.code, r.stderr)
			}
			if _, err := os.Stat(log); err == nil {
				b, _ := os.ReadFile(log)
				t.Errorf("sbx ran without --live: %s", b)
			}
			if strings.Contains(r.stdout, "稼働中の実体との比較") || strings.Contains(r.stdout, `"live"`) {
				t.Errorf("offline output changed:\n%s", r.stdout)
			}
		})
	}
}

func TestLiveTextComparesWithTheRunningSandbox(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", liveEnv)
	path, log := s.fakeSbx(t)

	// Act
	r := s.runPath(t, path, "--text", "--live")

	// Assert
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{"稼働中の実体との比較（--live）", "対象: web-app（稼働中） ズレ 1 件", "宣言と違うエージェントで動いている", "宣言: claude", "実体: codex"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q:\n%s", want, r.stdout)
		}
	}
	calls, _ := os.ReadFile(log)
	for _, line := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
		if !strings.HasSuffix(line, "--json --no-input") || !(strings.HasPrefix(line, "ls ") || strings.Contains(line, " ls ")) {
			t.Errorf("only read-only listings may run, got %q", line)
		}
	}
}

func TestFailOnCountsDriftOnlyWithLive(t *testing.T) {
	t.Parallel()
	// Arrange: the declaration alone stays below medium; the running
	// sandbox uses another agent, a medium drift.
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", liveEnv)
	path, _ := s.fakeSbx(t)

	// Act
	offline := s.runPath(t, path, "--text", "--fail-on=medium")
	withLive := s.runPath(t, path, "--text", "--live", "--fail-on=medium")

	// Assert
	if offline.code != 0 {
		t.Errorf("offline exit %d, want 0: %s", offline.code, offline.stderr)
	}
	if withLive.code != 1 {
		t.Errorf("--live exit %d, want 1: %s", withLive.code, withLive.stderr)
	}
}

func TestLiveJSONAddsALiveSection(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", liveEnv)
	path, _ := s.fakeSbx(t)

	// Act
	r := s.runPath(t, path, "--json", "--live")

	// Assert
	doc := r.json(t)
	l, ok := doc["live"].(map[string]any)
	if !ok || l["sandbox"] != "web-app" || len(l["drift"].([]any)) != 1 {
		t.Errorf("live = %v", doc["live"])
	}
	if doc["schemaVersion"] == nil && doc["meta"] == nil {
		t.Error("the plan must stay intact")
	}
}

func TestLiveWithoutSbxReportsAndKeepsGoing(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", liveEnv)

	// Act: PATH without sbx.
	r := s.runPath(t, "/usr/bin:/bin", "--text", "--live")

	// Assert
	if r.code != 0 || !strings.Contains(r.stdout, "sbx コマンドが見つからない") {
		t.Errorf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
}

func TestLiveAndOfflineCannotBeCombined(t *testing.T) {
	t.Parallel()
	// Act
	r := newSandbox(t).run(t, "--live", "--offline")

	// Assert
	if r.code != 2 || !strings.Contains(r.stderr, "--live and --offline cannot be combined") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestLiveJSONRedactsArgumentDerivedNameAndHostPort(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", strings.Replace(liveEnv, "name: web-app", "name: ${{ env.args.n }}", 1)+"args:\n  n:\n    default: web-app\n  port:\n    default: '42319'\nports:\n  - sandbox: 8080\n    host: ${{ env.args.port }}\n")
	path, _ := s.fakeSbx(t, `"ports":[]`, `"ports":[{"sandbox_port":8080,"host_port":8081,"protocol":"tcp"}]`)
	r := s.runPath(t, path, "--json", "--live")
	l := r.json(t)["live"].(map[string]any)
	if l["sandbox"] == nil || !strings.Contains(r.stdout, "PC 側のポート番号が異なる") || strings.Contains(r.stdout, "web-app") || strings.Contains(r.stdout, "42319") {
		t.Fatalf("unexpected live output: %v", l)
	}
}

func TestLivePartialFailureKeepsSandboxNamePrivate(t *testing.T) {
	for _, tc := range []struct{ command, area string }{{"policy ls web-app", "通信ルール"}, {"secret ls --sandbox web-app", "シークレット一覧"}} {
		t.Run(tc.area, func(t *testing.T) {
			s := newSandbox(t)
			s.write(t, "sbxenv.yaml", strings.Replace(liveEnv, "name: web-app", "name: ${{ env.args.n }}", 1)+"args:\n  n:\n    default: web-app\n")
			path, _ := s.fakeSbx(t, tc.command+" --json --no-input", "unused")

			r := s.runPath(t, path, "--json", "--live")

			l := r.json(t)["live"].(map[string]any)
			if r.code != 0 || strings.Contains(r.stdout+r.stderr, "web-app") || !strings.Contains(fmt.Sprint(l["problem"]), tc.area) {
				t.Fatalf("unexpected result: %+v", r)
			}
		})
	}
}

func TestLiveQueriesOnlyTheMatchedSandbox(t *testing.T) {
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", liveEnv)
	path, log := s.fakeSbx(t, `[{"name":"web-app"`, `[{"name":"other"},{"name":"web-app"`)

	r := s.runPath(t, path, "--json", "--live")

	if r.code != 0 {
		t.Fatal(r.stderr)
	}
	section := r.json(t)["live"].(map[string]any)
	if section["sandbox"] != "web-app" {
		t.Fatalf("unexpected matched sandbox: %v", section)
	}
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(calls), "other") {
		t.Errorf("queried an unrelated sandbox: %s", calls)
	}
}

func TestHelpAndSkillsSubcommands(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args []string
		want []string
		code int
	}{
		{"help command", []string{"help"}, []string{"Usage: sbxray", "For coding agents:", "sbxray skills get core"}, 0},
		{"help skills", []string{"help", "skills"}, []string{"sbxray skills get <name>", "--full"}, 0},
		{"skills default lists", []string{"skills"}, []string{"core", "ci", "live-drift", "memory", "disk"}, 0},
		{"skills list", []string{"skills", "list"}, []string{"core", "ci", "live-drift", "memory", "disk"}, 0},
		{"skills get core", []string{"skills", "get", "core"}, []string{"Rules for Agents", "--json"}, 0},
		{"skills get core full", []string{"skills", "get", "core", "--full"}, []string{"Rules for Agents", "Full Flag Reference", "Troubleshooting Common Exit 2 Errors", "--fail-on"}, 0},
		{"skills get ci", []string{"skills", "get", "ci"}, []string{"CI & Pull Request Gating", "--fail-on"}, 0},
		{"skills get live-drift", []string{"skills", "get", "live-drift"}, []string{"Live Sandbox Drift", "--live"}, 0},
		{"skills unknown", []string{"skills", "get", "nope"}, []string{"unknown skill"}, 2},
		{"skills missing name", []string{"skills", "get"}, []string{"missing skill name"}, 2},
		{"skills unknown subcommand", []string{"skills", "nope"}, []string{"unknown subcommand"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t)

			r := s.run(t, tc.args...)

			if r.code != tc.code {
				t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", r.code, tc.code, r.stdout, r.stderr)
			}
			out := r.stdout + r.stderr
			if strings.HasPrefix(r.stdout, "---\n") {
				t.Errorf("skills output should strip YAML frontmatter:\n%s", r.stdout)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output missing %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestDoubleDashAllowsFilenameMatchingSubcommand(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(t, "help", minimal)

	r := s.run(t, "--text", "--", "help")

	if r.code != 0 || !strings.Contains(r.stdout, "宣言の静的解析") {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
}

func TestDiscovery(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	schema := s.run(t, "describe")
	if schema.code != 0 || schema.stderr != "" {
		t.Fatal(schema)
	}
	if strings.Contains(schema.stdout, `\u003c`) || !strings.Contains(schema.stdout, "skills get <name>") {
		t.Errorf("describe JSON should not HTML-escape angle brackets:\n%s", schema.stdout)
	}
	doc := schema.json(t)
	for _, key := range []string{"version", "schemaVersion", "targetSbxVersion", "exitCodes", "commands", "flags", "jsonOutputFields"} {
		if doc[key] == nil {
			t.Errorf("missing %s", key)
		}
	}
	if doc["name"] != "sbxray" || s.run(t, "describe", "--json") != schema {
		t.Fatal("inconsistent describe contract")
	}
	for _, cmd := range []string{"skills", "help", "describe", "memory", "disk"} {
		r := s.run(t, "describe", cmd)
		topic := r.json(t)
		if r.code != 0 || topic["name"] != cmd || topic["usage"] == nil {
			t.Fatal(r)
		}
		if cmd == "skills" && len(topic["subcommands"].([]any)) != 2 || (cmd == "memory" || cmd == "disk") && len(topic["subcommands"].([]any)) != 1 {
			t.Fatal(topic)
		}
	}
	help := s.run(t, "help", "describe")
	if help.code != 0 || !strings.Contains(help.stdout, "Usage: sbxray describe") || s.run(t, "describe", "--help") != help {
		t.Fatal(help)
	}
	list := s.run(t, "skills", "list", "--json")
	if list.code != 0 || list != s.run(t, "skills", "--json") {
		t.Fatal(list)
	}
	skills := list.json(t)["skills"].([]any)
	if len(skills) != 5 {
		t.Fatal(skills)
	}
	for _, v := range skills {
		entry := v.(map[string]any)
		if entry["description"] == "" || entry["supportsFull"] != (entry["name"] == "core") {
			t.Fatal(entry)
		}
	}
	s.write(t, "describe", minimal)
	if r := s.run(t, "--", "describe"); r.code != 0 || !strings.Contains(r.stdout, "宣言の静的解析") {
		t.Fatal(r)
	}
}

func TestActionableErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args               []string
		message, candidate string
	}{
		{[]string{"--jsno"}, "unknown flag", "--json"},
		{[]string{"--fail-on=warnng"}, "--fail-on", "warning"},
		{[]string{"skills", "get", "cor"}, "unknown skill", "core"},
		{[]string{"skills", "lst"}, "unknown subcommand", "list"},
		{[]string{"describe", "skils"}, "unknown command", "skills"},
		{nil, "no environment file", ""},
	} {
		t.Run(tc.message, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t)
			plain := s.run(t, tc.args...)
			if plain.code != 2 || plain.stdout != "" || !strings.Contains(plain.stderr, "next_step: sbxray ") || !strings.Contains(plain.stderr, tc.message) || (tc.candidate != "" && !strings.Contains(plain.stderr, "candidates:")) {
				t.Fatal(plain)
			}
			r := s.run(t, append(tc.args, "--json")...)
			var doc struct {
				Error struct {
					Code, Message string
					Next          string `json:"next_step"`
					Candidates    []string
				}
			}
			if r.code != 2 || r.stdout != "" || json.Unmarshal([]byte(r.stderr), &doc) != nil {
				t.Fatal(r)
			}
			e := doc.Error
			if e.Code == "" || !strings.Contains(e.Message, tc.message) || !strings.HasPrefix(e.Next, "sbxray ") || (tc.candidate != "" && !slices.Contains(e.Candidates, tc.candidate)) || (tc.candidate == "" && e.Candidates != nil) {
				t.Fatal(e)
			}
		})
	}
}

func TestLiveJSONHidesASandboxNamePairedByWorkspace(t *testing.T) {
	t.Parallel()
	// Arrange: no name is declared, so the sandbox is found by its workspace.
	s := newSandbox(t)
	ws := filepath.Join(s.work, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	s.write(t, "sbxenv.yaml", strings.Replace(liveEnv, "name: web-app\n", "", 1)+"workspace: ./ws\n")
	quoted, _ := json.Marshal(ws)
	path, _ := s.fakeSbx(t, `"workspaces":[]`, `"workspaces":[`+string(quoted)+`]`)

	// Act
	r := s.runPath(t, path, "--json", "--live")

	// Assert: regression; live.sandbox carried sbx's raw name.
	l, _ := r.json(t)["live"].(map[string]any)
	if l["sandbox"] != "<redacted>-1" || strings.Contains(r.stdout, "web-app") {
		t.Errorf("live = %v", l)
	}
}

func TestLiveJSONDoesNotEscapeAngleBrackets(t *testing.T) {
	t.Parallel()
	// Arrange: a strict --json --live run with a drift whose value is hidden.
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", liveEnv)
	path, _ := s.fakeSbx(t)

	// Act
	r := s.runPath(t, path, "--json", "--live")

	// Assert: regression; the live section's encoder escaped HTML.
	if strings.Contains(r.stdout, `\u003c`) || !strings.Contains(r.stdout, "<redacted>") {
		t.Errorf("exit %d, stdout escapes < and >:\n%s%s", r.code, r.stdout, r.stderr)
	}
}

func TestLiveErrorShortensHome(t *testing.T) {
	t.Parallel()
	// Arrange: sbx ls fails naming a socket under $HOME.
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", liveEnv)
	path, _ := s.fakeSbx(t, `"ls --json --no-input") echo '[`, `"ls --json --no-input") echo "dial unix `+s.home+`/.sbx/daemon.sock: connection refused" >&2; exit 1; echo '[`)

	// Act: without --redact, sbx's error text is shown.
	r := s.runPath(t, path, "--text", "--live")

	// Assert: regression; the home directory appeared in full.
	if strings.Contains(r.stdout, s.home) || !strings.Contains(r.stdout, "~/.sbx/daemon.sock") {
		t.Errorf("stdout:\n%s", r.stdout)
	}
}

const memoryEnv = "schemaVersion: \"1\"\nname: web-app\nagent: claude\nsandboxOptions:\n  memory: 8g\n"

func TestMemoryDiagnoseStaysOfflineByDefault(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"memory", "diagnose"}, {"memory", "diagnose", "--json"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			// Arrange
			s := newSandbox(t)
			s.write(t, "sbxenv.yaml", memoryEnv)
			path, log := s.fakeSbx(t)

			// Act
			r := s.runPath(t, path, args...)

			// Assert
			if r.code != 0 {
				t.Fatalf("exit %d: %s", r.code, r.stderr)
			}
			if _, err := os.Stat(log); err == nil {
				b, _ := os.ReadFile(log)
				t.Errorf("sbx ran without --live: %s", b)
			}
			if !strings.Contains(r.stdout, "8g") || !strings.Contains(r.stdout, "--live") {
				t.Errorf("the declared limit and how to read sandboxes are missing:\n%s", r.stdout)
			}
		})
	}
}

func TestMemoryDiagnoseLiveRunsOnlySbxLs(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", memoryEnv)
	path, log := s.fakeSbx(t)

	// Act
	r := s.runPath(t, path, "memory", "diagnose", "--live")

	// Assert
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{"== ホスト（", "web-app  稼働中", "上限: 8.0 GiB（宣言 8g）", "ゲスト内の使用量: 不明", "手動で止めるなら: sbx stop web-app", "== ディスク整理の候補（メモリとは別の話です） ==", "sbx prune --dry-run"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q:\n%s", want, r.stdout)
		}
	}
	if calls, _ := os.ReadFile(log); strings.TrimSpace(string(calls)) != "ls --json --no-input" {
		t.Errorf("only sbx ls may run, got:\n%s", calls)
	}
	if strings.Contains(r.stdout, s.home) {
		t.Errorf("a host path leaked:\n%s", r.stdout)
	}
}

func TestMemoryDiagnoseJSONKeepsGuestHostAndLimitApart(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", memoryEnv)
	path, _ := s.fakeSbx(t, `"name":"web-app"`, `"name":"other-box"`)

	// Act
	r := s.runPath(t, path, "memory", "diagnose", "--json", "--live")

	// Assert
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	doc := r.json(t)
	if doc["kind"] != "memory-diagnosis" || doc["redaction"] != "strict" || doc["host"] == nil {
		t.Fatalf("doc = %v", doc)
	}
	rows := doc["sandboxes"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows = %v", rows)
	}
	for _, v := range rows {
		row := v.(map[string]any)
		if _, ok := row["guestUsageBytes"]; !ok || row["guestUsageBytes"] != nil {
			t.Errorf("guest usage must be present and null: %v", row)
		}
		if row["declared"] == false && (row["name"] != "<redacted>-1" || row["limit"].(map[string]any)["source"] != "unknown") {
			t.Errorf("a sandbox no file declares: %v", row)
		}
	}
	for _, c := range doc["stopCandidates"].([]any) {
		if cmd, ok := c.(map[string]any)["command"]; ok {
			t.Errorf("a hidden name must get no command: %v", cmd)
		}
	}
	if strings.Contains(r.stdout, "other-box") || strings.Contains(r.stdout, s.home) || strings.Contains(r.stdout, `\u003c`) {
		t.Errorf("strict JSON leaked a value or escaped <:\n%s", r.stdout)
	}
}

func TestMemoryDiagnoseReportsAMissingSbx(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", memoryEnv)

	// Act
	r := s.runPath(t, "/nonexistent", "memory", "diagnose", "--live")

	// Assert
	if r.code != 0 || !strings.Contains(r.stdout, "sbx コマンドが見つからない") || !strings.Contains(r.stdout, "止める候補は出していません") {
		t.Fatalf("exit %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
}

func TestMemoryUsageErrorsExitTwo(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	for _, args := range [][]string{
		{"memory", "bogus"}, {"memory", "diagnose", "--text", "--json"}, {"memory", "diagnose", "--live", "--offline"},
		{"memory", "diagnose", "."}, {"memory", "diagnose", "--fail-on=warning"}, {"memory", "diagnose", "--live=maybe"},
	} {
		if r := s.run(t, args...); r.code != 2 || !strings.Contains(r.stderr, "sbxray help memory") {
			t.Errorf("%v: exit %d, stderr %q", args, r.code, r.stderr)
		}
	}
	for _, args := range [][]string{{"memory"}, {"help", "memory"}, {"memory", "diagnose", "--help"}} {
		if r := s.run(t, args...); r.code != 0 || !strings.Contains(r.stdout, "Usage: sbxray memory diagnose") {
			t.Errorf("%v: exit %d, stdout %q", args, r.code, r.stdout)
		}
	}
}

const fullGuestDf = `Filesystem Type 1024-blocks Used Available Capacity Mounted on
overlay overlay 20971520 20520960 450560 98% /
host virtiofs 971350180 566480384 404869796 59% /work/secret-project
`

func TestDiskDiagnoseOutsideASandboxIsUnknown(t *testing.T) {
	t.Parallel()
	// Arrange: the test's environment has no SANDBOX_NAME.
	s := newSandbox(t)
	path, log := s.fakeSbx(t)

	// Act
	r := s.runPath(t, path, "disk", "diagnose")
	doc := s.runPath(t, path, "disk", "diagnose", "--json").json(t)

	// Assert
	if r.code != 0 || !strings.Contains(r.stdout, "判断できません") || !strings.Contains(r.stdout, "--snapshot") || !strings.Contains(r.stdout, "容量・空き・使用率: 不明") {
		t.Errorf("exit %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
	root := doc["filesystems"].([]any)[0].(map[string]any)
	if v, ok := root["bytes"]; !ok || v != nil || doc["status"] != "unknown" || doc["kind"] != "disk-diagnosis" {
		t.Errorf("doc = %v", doc)
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("disk diagnose ran sbx")
	}
}

func TestDiskDiagnoseSnapshot(t *testing.T) {
	t.Parallel()
	// Arrange
	s := newSandbox(t)
	s.write(t, "df.txt", fullGuestDf)

	// Act
	r := s.run(t, "disk", "diagnose", "--snapshot", "df.txt")
	j := s.run(t, "disk", "diagnose", "--json", "--snapshot=df.txt")
	s.write(t, "again.json", j.stdout)
	again := s.run(t, "disk", "diagnose", "--snapshot", "again.json")

	// Assert
	for _, got := range []result{r, again} {
		if got.code != 0 {
			t.Fatalf("exit %d: %s", got.code, got.stderr)
		}
		for _, want := range []string{"空き 440 MiB・使用率 98%", "HIGH", "inode: 不明", "ホストと共有しているディスク 1", "消してはいけないもの"} {
			if !strings.Contains(got.stdout, want) {
				t.Errorf("missing %q:\n%s", want, got.stdout)
			}
		}
	}
	if j.code != 0 || j.json(t)["status"] != "high" {
		t.Errorf("exit %d: %s", j.code, j.stdout)
	}
	if strings.Contains(r.stdout+j.stdout, "secret-project") {
		t.Error("a path from the snapshot leaked")
	}
}

func TestDiskUsageErrorsExitTwo(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(t, "secret-dir/bad.txt", "nothing")
	s.write(t, "secret-dir/big.txt", strings.Repeat("x", 1<<20+1))
	for _, args := range [][]string{
		{"bogus"}, {"diagnose", "--text", "--json"}, {"diagnose", "."}, {"diagnose", "--live"}, {"diagnose", "--json=maybe"},
		{"diagnose", "--snapshot"}, {"diagnose", "--snapshot="}, {"diagnose", "--snapshot", "secret-dir"},
		{"diagnose", "--snapshot", "secret-dir/none.txt"}, {"diagnose", "--snapshot", "secret-dir/bad.txt"}, {"diagnose", "--json", "--snapshot", "secret-dir/big.txt"},
	} {
		r := s.run(t, append([]string{"disk"}, args...)...)
		if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "sbxray help disk") || strings.Contains(r.stderr, "secret-dir") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, r.code, r.stdout, r.stderr)
		}
	}
	for _, args := range [][]string{{"disk"}, {"help", "disk"}, {"disk", "diagnose", "--help"}} {
		if r := s.run(t, args...); r.code != 0 || !strings.Contains(r.stdout, "Usage: sbxray disk diagnose") {
			t.Errorf("%v: exit %d, stdout %q", args, r.code, r.stdout)
		}
	}
}

// The help text, the describe contract, the skill list, and what the binary
// accepts must name the same commands and flags.
func TestHelpDescribeAndBehaviorAgree(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	root := s.run(t, "help").stdout
	doc := s.run(t, "describe").json(t)
	full := s.run(t, "skills", "get", "core", "--full").stdout
	if strings.Contains(full, "\n::") {
		t.Error("the full guide shows a directive")
	}
	for _, v := range doc["flags"].([]any) {
		if name := v.(map[string]any)["name"].(string); !strings.Contains(root, name) || !strings.Contains(full, name) {
			t.Errorf("%s is missing from help or the full guide", name)
		}
	}
	for _, v := range doc["commands"].([]any) {
		cmd := v.(map[string]any)
		name := cmd["name"].(string)
		help := s.run(t, "help", name)
		if help.code != 0 || !strings.Contains(root, "\n  "+name) || !strings.Contains(full, "`"+name+"`") {
			t.Errorf("%s: not in every guide, or has no help (exit %d)", name, help.code)
		}
		subs, _ := cmd["subcommands"].([]any)
		for _, v := range subs {
			sub := v.(map[string]any)
			flags, _ := sub["flags"].([]any)
			for _, v := range flags {
				flag := v.(map[string]any)
				option := flag["name"].(string)
				if !strings.Contains(help.stdout, option) {
					t.Errorf("help %s lacks %s", name, option)
				}
				args := []string{name, sub["name"].(string), option}
				if flag["type"] == "string" {
					args = append(args, "no-such-file")
				}
				if r := s.run(t, args...); strings.Contains(r.stderr, "unknown flag") {
					t.Errorf("%v: %s", args, r.stderr)
				}
			}
		}
	}
	for _, v := range s.run(t, "skills", "list", "--json").json(t)["skills"].([]any) {
		if name := v.(map[string]any)["name"].(string); !strings.Contains(s.run(t, "help", "skills").stdout, "skills get "+name) {
			t.Errorf("help skills lacks %s", name)
		}
	}
	if r := s.run(t, "help", "dsik"); r.code != 2 || !strings.Contains(r.stderr, "disk") {
		t.Errorf("an unknown topic: exit %d, stderr %q", r.code, r.stderr)
	}
}

// The fields of the JSON documents are explained by hand, so they are
// compared with what the binary emits.
func TestJSONFieldsAreDocumented(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(t, "sbxenv.yaml", memoryEnv)
	path, _ := s.fakeSbx(t)
	keys := func(doc map[string]any) []string {
		var out []string
		for k := range doc {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}

	plan := keys(s.runPath(t, path, "--json", "--live").json(t))
	declared := keys(s.run(t, "describe").json(t)["jsonOutputFields"].(map[string]any))
	if !slices.Equal(plan, declared) {
		t.Errorf("describe explains %v, the output has %v", declared, plan)
	}
	guides := map[string][]string{
		"core":   plan,
		"memory": keys(s.runPath(t, path, "memory", "diagnose", "--json", "--live").json(t)),
		"disk":   keys(s.run(t, "disk", "diagnose", "--json").json(t)),
	}
	for name, fields := range guides {
		guide := s.run(t, "skills", "get", name).stdout
		if strings.Contains(guide, "\n::") || strings.Contains(guide, "\n\n\n") {
			t.Errorf("the %s guide shows a directive or stray blank lines", name)
		}
		for _, f := range fields {
			if !strings.Contains(guide, "`"+f) {
				t.Errorf("the %s guide does not explain %s", name, f)
			}
		}
	}
}
