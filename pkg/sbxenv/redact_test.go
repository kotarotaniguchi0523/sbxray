package sbxenv_test

import (
	"cmp"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/kotarotaniguchi0523/sbxray/internal/loader"
	"github.com/kotarotaniguchi0523/sbxray/pkg/sbxenv"
)

// Each pseudo secret is planted in one place a value can enter the plan.
var pseudoSecrets = map[string]string{
	"ghp_PSEUDOSECRET0001": "env value",
	"sk-PSEUDOSECRET0002":  "literal secret value",
	"PSEUDOSECRET0003":     "secret command",
	"PseudoVault0004":      "op:// item name",
	"PSEUDOSECRET0005":     "--env-arg value",
	"PSEUDOSECRET0006":     "--env-args-file value",
	"PSEUDOSECRET0007":     "lifecycle command",
	"PSEUDOSECRET0008":     "mcp command argument",
	"PSEUDOSECRET0009":     "mcp url query",
	"PSEUDOSECRET0010":     "kit entry arg used in a hook",
	"PSEUDOSECRET0011":     "registry secret command",
	"PSEUDOSECRET0012":     "entrypoint",
	"PSEUDOSECRET0013":     "unknown capability config",
	"PSEUDOSECRET0014":     "--kit-arg value",
	"PSEUDOSECRET0015":     "arg default",
	"PSEUDOSECRET0016":     "--kit-args-file value",
}

const secretEnv = `schemaVersion: "1"
agent: claude
workspace: .
entrypoint: [/bin/run, --token=PSEUDOSECRET0012]
args:
  token:
    default: PSEUDOSECRET0015
  flagged:
    default: x
    enum: [x, y]
  filed:
    default: z
env:
  GH: ghp_PSEUDOSECRET0001
  FROM_ARG: ${{ env.args.token }}
  FROM_FLAG: ${{ env.args.flagged }}
  FROM_FILE: ${{ env.args.filed }}
secrets:
  literal:
    value: sk-PSEUDOSECRET0002
  cmd:
    command: vault read PSEUDOSECRET0003
  vault:
    ref: op://Private/PseudoVault0004/credential
registries:
  ghcr.io:
    secret:
      command: print PSEUDOSECRET0011
mcp:
  servers:
    - name: local
      command: server
      args: [--key, PSEUDOSECRET0008]
    - name: remote
      url: https://mcp.example.com/sse?token=PSEUDOSECRET0009
lifecycle:
  postCreate:
    - command: ./seed.sh --session PSEUDOSECRET0007
kits:
  - source: ./kits/k
    args:
      key: PSEUDOSECRET0010
`

const secretKit = `schemaVersion: "3"
kind: mixin
args:
  key:
    default: none
  other:
    default: none
  third:
    default: none
capabilities:
  - type: com.docker.sandbox/lifecycle@1
    config:
      install:
        - command: echo ${{ kit.args.key }} ${{ kit.args.other }} ${{ kit.args.third }}
  - type: io.example/custom@1
    optional: true
    config:
      apiKey: PSEUDOSECRET0013
`

func secretPlan(t *testing.T, mode sbxenv.Redaction) (*sbxenv.Plan, fixture) {
	t.Helper()
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", secretEnv)
	f.write(t, "kits/k/k.yaml", secretKit)
	f.write(t, "s.args", "filed=PSEUDOSECRET0006\n")
	f.write(t, "k.args", "third=PSEUDOSECRET0016\n")
	p := f.resolve(t, run{paths: []string{"."}, envArgsFiles: []string{"s.args"}, kitArgsFiles: []string{"k.args"},
		opts: sbxenv.ResolveOptions{Redaction: mode, EnvArgs: []string{"flagged=PSEUDOSECRET0005"}, KitArgs: []string{"other=PSEUDOSECRET0014"}}})
	return p, f
}

func TestStrictRedactionNeverExposesPseudoSecrets(t *testing.T) {
	t.Parallel()
	// Arrange / Act
	p, f := secretPlan(t, sbxenv.RedactStrict)
	out := toJSON(t, p)

	// Assert
	for secret, where := range pseudoSecrets {
		if strings.Contains(out, secret) {
			t.Errorf("strict plan leaks the %s (%s)", where, secret)
		}
	}
	if strings.Contains(out, f.home) {
		t.Error("strict plan leaks the home directory")
	}
	// The planted values did reach the analysis: diagnostics fired on them.
	requireDiag(t, p, "ENV_ARG_INVALID", sbxenv.LevelError)
	requireDiag(t, p, "SECRET_LITERAL", sbxenv.LevelWarning)
}

func TestStrictRedactionKeepsWhatAReviewerNeeds(t *testing.T) {
	t.Parallel()
	// Arrange / Act
	p, _ := secretPlan(t, sbxenv.RedactStrict)

	// Assert
	want := map[string]string{
		"secrets.vault":       "ref: op://<personal vault>/…",
		"secrets.literal":     "value: <literal value hidden>",
		"secrets.cmd":         "command: <redacted command>",
		"mcp.servers[remote]": "url: https://mcp.example.com/…",
		"env.GH":              "<redacted>",
		"workspace":           "<redacted>",
	}
	for id, w := range want {
		if got := item(t, p, id).Value; got != w {
			t.Errorf("%s = %q, want %q", id, got, w)
		}
	}
	if p.Meta.Redaction != sbxenv.RedactStrict {
		t.Errorf("meta.redaction = %q", p.Meta.Redaction)
	}
}

func TestVaultKindsAreClassified(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"op://Private/x/y":    "ref: op://<personal vault>/…",
		"op://Team Vault/x/y": "ref: op://<shared vault>/…",
		"awssm://prod/db":     "ref: awssm://<redacted>",
		"no-scheme-ref":       "ref: <redacted reference>",
	}
	for ref, want := range cases {
		t.Run(ref, func(t *testing.T) {
			t.Parallel()
			// Arrange
			f := newFixture(t)
			f.write(t, "sbxenv.yaml", minimal+"secrets:\n  s:\n    ref: \""+ref+"\"\n")

			// Act
			p := f.resolve(t, run{paths: []string{"."}})

			// Assert
			if got := item(t, p, "secrets.s").Value; got != want {
				t.Errorf("value = %q, want %q", got, want)
			}
		})
	}
}

func TestHomeOnlyRedactionShowsValuesButNeverLiteralSecrets(t *testing.T) {
	t.Parallel()
	// Arrange / Act
	p, f := secretPlan(t, sbxenv.RedactHome)
	out := toJSON(t, p)

	// Assert
	if strings.Contains(out, "sk-PSEUDOSECRET0002") {
		t.Error("literal secret values must never be copied, in any mode")
	}
	if strings.Contains(out, f.home+"/") {
		t.Error("$HOME must be shortened to ~ in every mode")
	}
	if got := item(t, p, "env.GH").Value; got != "ghp_PSEUDOSECRET0001" {
		t.Errorf("a local TTY shows env values: %q", got)
	}
}

func TestHomeShorteningRespectsPathBoundaries(t *testing.T) {
	t.Parallel()
	// Arrange
	f := newFixture(t)
	sibling := f.home + "-other/data" // shares the prefix but is a different directory
	f.write(t, "sbxenv.yaml", minimal+"env:\n  A: "+f.home+"/x\n  B: "+sibling+"\n  C: "+f.home+"\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{Redaction: sbxenv.RedactHome}})

	// Assert
	for id, want := range map[string]string{"env.A": "~/x", "env.B": sibling, "env.C": "~"} {
		if got := item(t, p, id).Value; got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
}

func TestParseErrorsNeverQuoteContent(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"unterminated quote": "schemaVersion: \"1\"\nenv:\n  TOKEN: \"PSEUDOSECRET0099\n  other: [\n",
		"tab indentation":    "a:\n\tb: PSEUDOSECRET0098\n",
		"bad mapping":        "a: b: PSEUDOSECRET0097\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			f := newFixture(t)
			f.write(t, "sbxenv.yaml", content)

			// Act
			_, err := f.resolveErr(t, run{paths: []string{"."}})

			// Assert
			if err == nil {
				t.Fatal("expected a parse error")
			}
			if strings.Contains(err.Error(), "PSEUDOSECRET") || strings.Contains(err.Error(), f.home) {
				t.Errorf("error leaks content or home: %v", err)
			}
		})
	}
}

func TestHomeIsNotReplacedInsideAnotherPath(t *testing.T) {
	t.Parallel()
	// Arrange
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"env:\n  A: /private"+f.home+"/x\n  B: PATH="+f.home+"/bin\n  C: \""+f.home+"/a:"+f.home+"/b\"\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{Redaction: sbxenv.RedactHome}})

	// Assert
	want := map[string]string{"env.A": "/private" + f.home + "/x", "env.B": "PATH=~/bin", "env.C": "~/a:~/b"}
	for id, w := range want {
		if got := item(t, p, id).Value; got != w {
			t.Errorf("%s = %q, want %q", id, got, w)
		}
	}
}

func TestCredentialsAndScalarSecretsAreHiddenInEveryMode(t *testing.T) {
	t.Parallel()
	for _, mode := range []sbxenv.Redaction{sbxenv.RedactHome, sbxenv.RedactStrict} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()
			// Arrange
			f := newFixture(t)
			// The credential-shaped URLs are assembled at run time so the
			// repository's own secret scan does not flag this fixture.
			cred := func(n string) string { return "user" + ":" + "PSEUDOSECRET" + n + "@" }
			f.write(t, "sbxenv.yaml", minimal+"secrets:\n  scalar: PSEUDOSECRET0101\n"+
				"sandboxOptions:\n  template: "+cred("0102")+"ghcr.io/example/base:1\n"+
				"mcp:\n  servers:\n    - name: remote\n      url: https://"+cred("0103")+"mcp.example.com/sse\n"+
				"kits:\n  - git+https://"+cred("0104")+"github.com/org/repo.git#ref=abc\n")

			// Act
			p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{Redaction: mode}})
			out := toJSON(t, p)

			// Assert
			for _, secret := range []string{"PSEUDOSECRET0101", "PSEUDOSECRET0102", "PSEUDOSECRET0103", "PSEUDOSECRET0104"} {
				if strings.Contains(out, secret) {
					t.Errorf("%s mode leaks %s", mode, secret)
				}
			}
			if got := item(t, p, "secrets.scalar").Value; got != "<literal value hidden>" {
				t.Errorf("scalar secret = %q", got)
			}
			if !hasItem(p, "kits[git+https://<credentials>@github.com/org/repo.git#ref=abc]") {
				t.Error("the kit stays identifiable without its credentials")
			}
		})
	}
}

func TestStrictHidesArgumentValuesWhereverTheyFlow(t *testing.T) {
	t.Parallel()
	// Arrange
	f := newFixture(t)
	f.write(t, "kits/k/k.yaml", "schemaVersion: \"3\"\nkind: mixin\nargs:\n  host:\n    default: none\ncapabilities:\n  - type: com.docker.sandbox/network-policy@1\n    config:\n      runtime:\n        allow: [\"${{ kit.args.host }}.example.com\"]\n")
	f.write(t, "sbxenv.yaml", minimal+"args:\n  n:\n    default: x\nname: ${{ env.args.n }}\nworkspace: ./${{ env.args.n }}\nkits:\n  - source: ./kits/k\n    args:\n      host: ${{ env.args.n }}\n")

	// Act
	strict := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{EnvArgs: []string{"n=PSEUDOSECRET0105"}}})
	local := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{EnvArgs: []string{"n=PSEUDOSECRET0105"}, Redaction: sbxenv.RedactHome}})

	// Assert
	if strings.Contains(toJSON(t, strict), "PSEUDOSECRET0105") {
		t.Error("strict output leaks an argument value through name, workspace, or a kit")
	}
	if got := item(t, strict, "workspace").Value; got != "<redacted>" {
		t.Errorf("strict workspace = %q, want the host path hidden", got)
	}
	if !hasItem(strict, "kit:k/network-policy@1/runtime.allow/<redacted>.example.com") {
		t.Error("strict egress should keep its shape with the value hidden")
	}
	if !hasItem(local, "kit:k/network-policy@1/runtime.allow/PSEUDOSECRET0105.example.com") {
		t.Error("a local view shows the real resolved domain")
	}
}

func TestStrictHidesHostPathsButKeepsFileNames(t *testing.T) {
	t.Parallel()
	// Arrange: host paths in every place a plan names one.
	f := newFixture(t)
	abs := filepath.Join(f.proj, "kits", "abs")
	f.write(t, "x.args", "")
	f.write(t, "sbxenv.yaml", minimal+"additionalWorkspaces:\n  - path: ../other\nkits:\n  - source: "+abs+"\n  - source: ./kits/rel\n")
	r := run{paths: []string{"."}, envArgsFiles: []string{"x.args"}}

	// Act
	strict := f.resolve(t, r)
	r.opts.Redaction = sbxenv.RedactHome
	local := f.resolve(t, r)

	// Assert
	if out := toJSON(t, strict); strings.Contains(out, f.home) || strings.Contains(out, "~/proj") || strings.Contains(out, "/proj") || strings.Contains(out, "/other") {
		t.Errorf("strict output names a host path:\n%s", out)
	}
	var files []string
	for _, s := range strict.Meta.Sources {
		files = append(files, s.Path)
	}
	if !slices.Contains(files, "<redacted>/sbxenv.yaml") || !slices.Contains(files, "<redacted>/x.args") {
		t.Errorf("strict sources = %v, want each file by its name", files)
	}
	if strict.Invocation.ProjectDir != "<redacted>" || item(t, strict, "additionalWorkspaces[<redacted>]").Value != "<redacted>" {
		t.Errorf("projectDir = %q", strict.Invocation.ProjectDir)
	}
	if !hasItem(strict, "kits[<redacted>]") || !hasItem(strict, "kits[./kits/rel]") {
		t.Error("an absolute kit source is hidden; a relative one stays")
	}
	if local.Invocation.ProjectDir != filepath.FromSlash("~/proj") || local.Meta.Sources[0].Path != filepath.FromSlash("~/proj/sbxenv.yaml") || !hasItem(local, "kits["+filepath.FromSlash("~/proj/kits/abs")+"]") {
		t.Errorf("a local view shortens $HOME only: %q %q", local.Invocation.ProjectDir, local.Meta.Sources[0].Path)
	}
}

func TestStrictHidesHostPathsThatReachOtherFields(t *testing.T) {
	t.Parallel()
	// Arrange: the project directory in a sandbox target, an absolute kit
	// through an argument, two absolute kits with one name, and a mount
	// written as a list.
	f := newFixture(t)
	other := t.TempDir()
	f.write(t, "sbxenv.yaml", minimal+"args:\n  root:\n    default: "+other+"\n"+
		"additionalWorkspaces:\n  - path: .\n    target: ${{ env.projectDir }}/src\n"+
		"kits:\n  - source: ${{ env.args.root }}/private/team/kit\n  - source: "+filepath.Join(f.proj, "a", "kit")+"\n  - source: "+filepath.Join(f.proj, "b", "kit")+"\n"+
		"mounts:\n  /cache:\n    - "+filepath.Join(f.proj, "cache")+"\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, f.home) || strings.Contains(out, other) || strings.Contains(out, "/proj") || strings.Contains(out, "private/team") {
		t.Errorf("strict output names a host path:\n%s", out)
	}
	if !hasItem(p, "additionalWorkspaces[<redacted>/src]") {
		t.Error("the project directory in a target is hidden, the rest of the target stays")
	}
	for _, id := range []string{"kits[<redacted>]", "kits[<redacted>#2]", "kits[<redacted>#3]"} {
		if !hasItem(p, id) {
			t.Errorf("no item %s: absolute kits are hidden and numbered", id)
		}
	}
	gaps := map[string]bool{}
	for _, c := range p.Coverage {
		gaps[c.Ref] = true
	}
	if !gaps["<redacted>#2"] || !gaps["<redacted>#3"] {
		t.Errorf("coverage %v: each unreadable kit keeps its own gap", gaps)
	}
}

func TestStrictHidesTheNameOfAKitTakenFromItsDirectory(t *testing.T) {
	t.Parallel()
	// Arrange: a kit in the project directory itself (kits: [.]), whose
	// handle and descriptor are named after that directory, and one by an
	// absolute path.
	f := newFixture(t)
	kit := "schemaVersion: \"3\"\nkind: mixin\ncapabilities:\n  - type: com.docker.sandbox/network-policy@1\n    config:\n      runtime:\n        allow: [\"example.com\"]\n"
	f.write(t, "proj.yaml", kit)
	f.write(t, "canarykit/canarykit.yaml", kit)
	f.write(t, "sbxenv.yaml", minimal+"kits:\n  - source: .\n  - source: "+filepath.Join(f.proj, "canarykit")+"\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "canarykit") || strings.Contains(out, `"proj"`) || strings.Contains(out, "proj.yaml") || strings.Contains(out, "/proj") || strings.Contains(out, "kit:proj") {
		t.Errorf("strict output names a kit directory:\n%s", out)
	}
	if !hasItem(p, "kits[.]") || !hasItem(p, "kit:<redacted>/network-policy@1/runtime.allow/example.com") {
		t.Error("the kit is still listed and expanded, by a hidden handle")
	}
}

func TestStrictHidesHostTextThatReachesDiagnostics(t *testing.T) {
	t.Parallel()
	canaryKit := "schemaVersion: \"3\"\nkind: mixin\ncapabilities:\n  - type: com.docker.sandbox/network-policy@1\n    config:\n      runtime:\n        allow: [\"example.com\"]\n"
	argKit := "schemaVersion: \"3\"\nkind: mixin\nargs:\n  x:\n    default: none\ncapabilities:\n" +
		"  - type: com.docker.sandbox/host-mount@1\n    config: {path: \"${{ kit.args.x }}\", mode: \"${{ kit.args.x }}\"}\n" +
		"  - type: com.docker.sandbox/host-mount@1\n    config: {path: \"${{ kit.args.x }}\"}\n" +
		"  - type: com.docker.sandbox/ssh-agent@1\n    config: {phase: \"${{ kit.args.x }}\"}\n"
	for _, tc := range []struct {
		name, env string
		files     map[string]string
		args      []string
		dir, code string // where the environment file is, and a diagnostic it must raise
	}{
		{"mcp name and port from the project directory", minimal +
			"mcp:\n  servers:\n    - name: ${{ env.fileDir }}\n" +
			"ports:\n  - sandbox: ${{ env.projectDir }}\n    hostIP: 0.0.0.0\n", nil, nil, "", "MCP_SOURCE_COUNT"},
		{"a relative kit named by an argument", minimal + "args:\n  leaf: {}\nkits:\n  - source: ./${{ env.args.leaf }}\n",
			map[string]string{"CANARYleaf/CANARYleaf.yaml": canaryKit}, []string{"leaf=CANARYleaf"}, "", ""},
		{"an agent named by an argument matches a kit at .", "schemaVersion: \"1\"\nagent: ${{ env.args.agent }}\nargs:\n  agent: {}\nkits:\n  - source: .\n",
			map[string]string{"CANARYagent/CANARYagent.yaml": canaryKit}, []string{"agent=CANARYagent"}, "CANARYagent", "AGENT_NOT_WORKLOAD"},
		{"a built-in agent named by an argument", "schemaVersion: \"1\"\nagent: ${{ env.args.agent }}\nargs:\n  agent: {}\n",
			nil, []string{"agent=CANARYagent"}, "", ""},
		{"kit capabilities fed the project directory", minimal + "kits:\n  - source: ./k\n    args:\n      x: ${{ env.projectDir }}\n",
			map[string]string{"k/k.yaml": argKit}, nil, "", "HOST_MOUNT_CONFLICT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			f := newFixture(t)
			for rel, body := range tc.files {
				f.write(t, rel, body)
			}
			dir := cmp.Or(tc.dir, ".")
			f.write(t, dir+"/sbxenv.yaml", tc.env)

			// Act
			p := f.resolve(t, run{paths: []string{dir}, opts: sbxenv.ResolveOptions{EnvArgs: tc.args}})

			// Assert
			if out := toJSON(t, p); strings.Contains(out, "CANARY") || strings.Contains(out, f.home) || strings.Contains(out, "/proj") {
				t.Errorf("strict output names host text:\n%s", out)
			}
			if tc.code != "" && len(diags(p, tc.code)) == 0 {
				t.Errorf("no %s: the case does not reach the diagnostic it tests", tc.code)
			}
			for _, d := range p.Diagnostics {
				if d.ItemID != "" && !hasItem(p, d.ItemID) && !strings.HasPrefix(d.ItemID, "kits[") {
					t.Errorf("diagnostic %s points to %q, which is not an item", d.Code, d.ItemID)
				}
			}
		})
	}
}

func TestStrictHidesAKitDescriptorNamedByAnArgument(t *testing.T) {
	t.Parallel()
	// Arrange: a short argument (below what scrub removes) names the kit
	// directory, and so its descriptor.
	f := newFixture(t)
	f.write(t, "kits/alpha/alpha.yaml", "schemaVersion: \"3\"\nkind: mixin\n")
	f.write(t, "sbxenv.yaml", minimal+"args:\n  team: {}\nkits:\n  - source: ./kits/${{ env.args.team }}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{EnvArgs: []string{"team=alpha"}}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "alpha") {
		t.Errorf("strict output names the argument through the descriptor:\n%s", out)
	}
}

func TestEveryModeStripsCredentialsFromAHomeKitReference(t *testing.T) {
	t.Parallel()
	// Arrange: a reference that starts with ~ but carries credentials.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"kits:\n  - source: \"~build:PSEUDOTOKEN@registry.example/kit\"\n")

	for _, mode := range []sbxenv.Redaction{sbxenv.RedactHome, sbxenv.RedactStrict} {
		// Act
		p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{Redaction: mode}})

		// Assert
		if out := toJSON(t, p); strings.Contains(out, "PSEUDOTOKEN") {
			t.Errorf("%s output names the credentials:\n%s", mode, out)
		}
	}
}

func TestStrictNumbersFilesWithOneName(t *testing.T) {
	t.Parallel()
	// Arrange: two layers named sbxenv.yaml in different directories.
	f := newFixture(t)
	f.write(t, "a/sbxenv.yaml", minimal)
	f.write(t, "b/sbxenv.yaml", "agent: codex\n")

	// Act
	p := f.resolve(t, run{paths: []string{"a", "b"}})

	// Assert
	var paths []string
	for _, s := range p.Meta.Sources {
		paths = append(paths, s.Path)
	}
	if want := []string{"<redacted>/sbxenv.yaml", "<redacted>#2/sbxenv.yaml"}; !slices.Equal(paths, want) {
		t.Errorf("sources %v, want %v: each layer keeps its own name", paths, want)
	}
}

func TestStrictHidesHostPathsThatTextRepeats(t *testing.T) {
	t.Parallel()
	// Arrange: kit capabilities given the parent of the environment
	// file's directory, and one whose name has a quote; a lifecycle entry
	// that repeats the workspace path.
	mountKit := "schemaVersion: \"3\"\nkind: mixin\nargs:\n  x:\n    default: none\ncapabilities:\n" +
		"  - type: com.docker.sandbox/host-mount@1\n    config: {path: \"${{ kit.args.x }}\"}\n" +
		"  - type: com.docker.sandbox/host-mount@1\n    config: {path: \"${{ kit.args.x }}\"}\n" +
		"  - type: com.docker.sandbox/ssh-agent@1\n    config: {phase: \"${{ kit.args.x }}\"}\n"
	for _, tc := range []struct{ name, dir, env, code string }{
		{"the parent directory", "CANARYparent/project", minimal + "kits:\n  - source: ./k\n    args:\n      x: ${{ env.fileDir }}/..\n", "HOST_MOUNT_CONFLICT"},
		{"a quoted directory name", `CANARY"project`, minimal + "kits:\n  - source: ./k\n    args:\n      x: ${{ env.fileDir }}\n", "SSH_AGENT_INVALID"},
		{"a workspace repeated in a lifecycle name", ".", minimal + "workspace: /work/CANARYoutside\nlifecycle:\n  initialize:\n    - name: Prepare /work/CANARYoutside\n      command: echo\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" && strings.Contains(tc.dir, `"`) {
				t.Skip("Windows does not allow \" in a directory name")
			}
			f := newFixture(t)
			f.write(t, tc.dir+"/k/k.yaml", mountKit)
			f.write(t, tc.dir+"/sbxenv.yaml", tc.env)

			// Act
			p := f.resolve(t, run{paths: []string{tc.dir}})

			// Assert
			if out := toJSON(t, p); strings.Contains(out, "CANARY") || strings.Contains(out, f.home) {
				t.Errorf("strict output names a host path:\n%s", out)
			}
			if tc.code != "" && len(diags(p, tc.code)) == 0 {
				t.Errorf("no %s: the case does not reach the diagnostic it tests", tc.code)
			}
		})
	}
}

func TestStrictKeepsThePlanStructureWhenArgumentsShareItsWords(t *testing.T) {
	t.Parallel()
	// Arrange: argument values that are also a diagnostic level, two
	// environment keys and a secret name, and two ports named by
	// arguments, of which only the second binds every interface.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"args:\n  verbosity: {default: warning}\n  a: {default: alpha1}\n  b: {default: bravo2}\n  s: {default: CANARYprivate}\n  p1: {default: \"8081\"}\n  p2: {default: \"8082\"}\n"+
		"env:\n  alpha1: a\n  bravo2: b\n"+
		"secrets:\n  CANARYprivate: {ref: op://Private/x/y}\n"+
		"ports:\n  - sandbox: ${{ env.args.p1 }}\n  - sandbox: ${{ env.args.p2 }}\n    hostIP: 0.0.0.0\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	d := requireDiag(t, p, "PORT_ALL_INTERFACES", sbxenv.LevelWarning)
	it := item(t, p, d.ItemID)
	if len(it.Origins) == 0 || it.Origins[0].Line != d.Origins[0].Line {
		t.Errorf("PORT_ALL_INTERFACES points to %s, not the port it is about", d.ItemID)
	}
	ids := map[string]bool{}
	for _, it := range p.Items {
		if ids[it.ID] {
			t.Errorf("two items share the ID %s", it.ID)
		}
		ids[it.ID] = true
	}
	for _, id := range []string{"env.alpha1", "env.bravo2", "secrets.CANARYprivate"} {
		if !ids[id] {
			t.Errorf("no item %s: a key the file spells out stays", id)
		}
	}
	for _, s := range p.Declared.Secrets {
		if !ids[s.ItemID] {
			t.Errorf("the live comparison names %s, which is not an item", s.ItemID)
		}
	}
}

func TestStrictHidesAModeAKitArgumentSets(t *testing.T) {
	t.Parallel()
	// Arrange
	f := newFixture(t)
	f.write(t, "k/k.yaml", "schemaVersion: \"3\"\nkind: mixin\nargs:\n  mode:\n    default: \"0700\"\ncapabilities:\n"+
		"  - type: com.docker.sandbox/host-mount@1\n    config: {path: /work/cache/k, mode: \"${{ kit.args.mode }}\"}\n")
	f.write(t, "sbxenv.yaml", minimal+"kits:\n  - source: ./k\n    args:\n      mode: \"7531\"\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "7531") {
		t.Errorf("strict output shows the argument as a mode:\n%s", out)
	}
}

// referencesResolve fails when a diagnostic or boundary names an item ID
// the plan does not have, or two items share one.
func referencesResolve(t *testing.T, p *sbxenv.Plan) {
	t.Helper()
	ids := map[string]bool{}
	for _, it := range p.Items {
		if ids[it.ID] {
			t.Errorf("two items share the ID %s", it.ID)
		}
		ids[it.ID] = true
	}
	for _, d := range p.Diagnostics {
		if d.ItemID != "" && !ids[d.ItemID] && !strings.HasPrefix(d.ItemID, "kits[") {
			t.Errorf("diagnostic %s points to %q, which is not an item", d.Code, d.ItemID)
		}
	}
	for _, b := range p.Boundaries {
		if !ids[b.ItemID] {
			t.Errorf("boundary %s points to %q, which is not an item", b.Kind, b.ItemID)
		}
	}
}

func TestStrictScrubKeepsItemsApartAndPathsWhole(t *testing.T) {
	t.Parallel()
	// Arrange: workspaces whose hidden paths make two IDs alike, a short
	// host path a lifecycle name repeats, and names that only start like
	// a hidden path.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"workspace: /work/alpha\n"+
		"additionalWorkspaces:\n  - {path: /work/bravo, target: /work/alpha}\n  - {path: /xy, target: /work/bravo}\n"+
		"lifecycle:\n  initialize:\n    - name: Prepare /xy, then /xyz, ./xy/report and /xy.yaml\n      command: echo\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	referencesResolve(t, p)
	it := item(t, p, "lifecycle.initialize[0]")
	if name, _ := field(it, "name"); name != "Prepare <redacted>, then /xyz, ./xy/report and <redacted>.yaml" {
		t.Errorf("lifecycle name %q: the host path goes, also before a dot; longer and relative names stay", name)
	}
}

func TestStrictHidesWhatTheLiveComparisonShows(t *testing.T) {
	t.Parallel()
	// Arrange: an MCP server named like the workspace path, and a
	// workspace an argument completes, which a lifecycle name repeats.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"args:\n  who: {default: CANARYworkspace}\nworkspace: /work/${{ env.args.who }}\n"+
		"lifecycle:\n  initialize:\n    - name: Prepare /work/CANARYworkspace\n      command: echo\n"+
		"mcp:\n  servers:\n    - {name: /work/CANARYworkspace, command: srv}\n"+
		"secrets:\n  /work/CANARYworkspace: {ref: op://Private/x/y}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "CANARY") {
		t.Errorf("strict output names the workspace:\n%s", out)
	}
	for _, m := range p.Declared.MCP {
		if strings.Contains(m.Shown, "CANARY") {
			t.Errorf("the live comparison shows the MCP server as %q", m.Shown)
		}
	}
	for _, s := range p.Declared.Secrets {
		if strings.Contains(s.Shown, "CANARY") {
			t.Errorf("the live comparison shows the secret as %q", s.Shown)
		}
	}
}

func TestStrictHidesKitArgumentsInCredentials(t *testing.T) {
	t.Parallel()
	// Arrange: phases and proxyManaged set by kit arguments, and a
	// service an argument names whose binding misses a domain.
	f := newFixture(t)
	f.write(t, "k/k.yaml", "schemaVersion: \"3\"\nkind: mixin\nargs:\n  phase: {default: CANARYphase}\n  proxy: {default: CANARYproxy}\n  svc: {default: example}\ncapabilities:\n"+
		"  - type: com.docker.sandbox/credential@1\n    config:\n      service: \"${{ kit.args.svc }}\"\n      phase: runtime\n"+
		"      apiKey: {name: EXAMPLE_TOKEN, proxyManaged: \"${{ kit.args.proxy }}\", inject: [{domain: some.test, header: Authorization}]}\n"+
		"  - type: com.docker.sandbox/credential@1\n    config:\n      service: other\n      phase: [\"${{ kit.args.phase }}\", \"${{ kit.args.phase }}\"]\n"+
		"      apiKey: {name: OTHER_TOKEN, inject: [{domain: other.test, header: Authorization}]}\n"+
		"  - type: com.docker.sandbox/ssh-agent@1\n    config: {phase: [\"${{ kit.args.phase }}\", \"${{ kit.args.phase }}\"]}\n")
	f.write(t, "sbxenv.yaml", minimal+"kits: [./k]\nbindings:\n  example: {apiKey: {domains: [other.test]}}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "CANARY") {
		t.Errorf("strict output shows a kit argument:\n%s", out)
	}
	for _, code := range []string{"BINDING_DOMAIN_MISSING", "CREDENTIAL_INVALID", "SSH_AGENT_INVALID"} {
		if len(diags(p, code)) == 0 {
			t.Errorf("no %s: the case does not reach the diagnostic it tests", code)
		}
	}
	referencesResolve(t, p)
}

func TestAMissingKitDescriptorIsNamedUnlessItsDirectoryIsHidden(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode sbxenv.Redaction
		want string
	}{
		{sbxenv.RedactHome, "no kit descriptor (emptykit.yaml,"},
		{sbxenv.RedactStrict, "no kit descriptor (<redacted>.yaml,"},
	} {
		// Arrange: an empty kit directory given by its absolute path.
		f := newFixture(t)
		f.write(t, "emptykit/.keep", "")
		f.write(t, "sbxenv.yaml", minimal+"kits:\n  - source: "+filepath.Join(f.proj, "emptykit")+"\n")

		// Act
		p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{Redaction: tc.mode}})

		// Assert
		cov := coverage(p, sbxenv.CoverageKitLoadFailed)
		if len(cov) != 1 || !strings.Contains(cov[0].Reason, tc.want) {
			t.Errorf("%s coverage %+v, want a reason with %q", tc.mode, cov, tc.want)
		}
	}
}

func TestStrictHidesNamesThatRepeatAHiddenPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, env string
		args      []string
	}{
		{"a binding service", "workspace: /work/CANARYkey\nbindings:\n  /work/CANARYkey: {apiKey: {domains: [x.test]}}\n", nil},
		{"a ZIP kit an argument names", "args:\n  archive: {}\nkits:\n  - source: ${{ env.args.archive }}\nmcp:\n  servers:\n    - {name: /outside/CANARYarchive.zip, command: srv}\n",
			[]string{"archive=/outside/CANARYarchive.zip"}},
		{"a Windows kit in the other spelling", "kits:\n  - source: C:/example/CANARYwindows.zip\nmcp:\n  servers:\n    - {name: 'C:\\example\\CANARYwindows.zip', command: srv}\n", nil},
		{"a workspace written with ~", "workspace: ~/CANARYtilde\nmcp:\n  servers:\n    - {name: ~/CANARYtilde, command: srv}\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			f := newFixture(t)
			f.write(t, "sbxenv.yaml", minimal+tc.env)

			// Act
			p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{EnvArgs: tc.args}})

			// Assert
			if out := toJSON(t, p); strings.Contains(out, "CANARY") {
				t.Errorf("strict output repeats a hidden path:\n%s", out)
			}
			referencesResolve(t, p)
		})
	}
}

func TestStrictLiveComparisonNamesEachRenumberedItem(t *testing.T) {
	t.Parallel()
	// Arrange: two workspaces whose IDs the scrub makes alike.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"args:\n  t: {default: /sandbox/second}\nworkspace: /work/alpha\n"+
		"additionalWorkspaces:\n  - {path: /work/bravo, target: /work/alpha}\n  - {path: /work/charlie, target: \"${{ env.args.t }}\"}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	var got []string
	for _, w := range p.Declared.Workspaces {
		if !w.Primary {
			got = append(got, w.ItemID)
		}
	}
	if want := []string{"additionalWorkspaces[<redacted>]", "additionalWorkspaces[<redacted>]#2"}; !slices.Equal(got, want) {
		t.Errorf("the live comparison names %v, want %v", got, want)
	}
	referencesResolve(t, p)
}

func TestHomeModeDoesNotNumberKitsAlike(t *testing.T) {
	t.Parallel()
	// Arrange: two Git kits that differ only in their credentials.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"kits:\n  - https://a:PSEUDOTOKEN1@git.example/repo.git\n  - https://b:PSEUDOTOKEN2@git.example/repo.git\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{Redaction: sbxenv.RedactHome}})

	// Assert
	for _, c := range coverage(p, sbxenv.CoverageRemoteKit) {
		if strings.Contains(c.Ref, "#") {
			t.Errorf("coverage ref %q: only strict redaction numbers kits it shows alike", c.Ref)
		}
	}
}

func TestStrictKeepsURLsAndKitsApart(t *testing.T) {
	t.Parallel()
	// Arrange: a workspace /api and a URL whose host is api; a hidden
	// kit and one an argument names, which both show as <redacted>.
	f := newFixture(t)
	kit := "schemaVersion: \"3\"\nkind: mixin\ncapabilities:\n  - type: com.docker.sandbox/network-policy@1\n    config:\n      runtime:\n        allow: [\"%s.example\"]\n"
	f.write(t, "abskit/abskit.yaml", fmt.Sprintf(kit, "one"))
	f.write(t, "argkit/argkit.yaml", fmt.Sprintf(kit, "two"))
	f.write(t, "sbxenv.yaml", minimal+"workspace: /api\nargs:\n  team: {default: argkit}\n"+
		"kits:\n  - source: "+filepath.Join(f.proj, "abskit")+"\n  - source: ./${{ env.args.team }}\n"+
		"mcp:\n  servers:\n    - {name: remote, url: \"https://api:8443/sse\"}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); !strings.Contains(out, "https://api:8443") {
		t.Errorf("the URL lost its host:\n%s", out)
	}
	kits := map[string]string{}
	for _, it := range p.Items {
		for _, host := range []string{"one.example", "two.example"} {
			if it.Kit != "" && strings.Contains(it.Value, host) {
				kits[host] = it.Kit
			}
		}
	}
	if len(kits) != 2 || kits["one.example"] == kits["two.example"] {
		t.Errorf("capabilities by kit %v: two kits shown alike keep their own handles", kits)
	}
}

func TestStrictHidesAHostPathRepeatedAfterSlashesOrWithTilde(t *testing.T) {
	t.Parallel()
	// Arrange: a kit host-mount whose sandbox path repeats the host
	// directory mounted there, a file:// URL to the workspace, and a
	// workspace written with ~ that a binding names in full.
	f := newFixture(t)
	f.write(t, "k/k.yaml", "schemaVersion: \"3\"\nkind: mixin\ncapabilities:\n  - type: com.docker.sandbox/host-mount@1\n    config: {path: /work/CANARYmount}\n")
	f.write(t, "sbxenv.yaml", minimal+"kits: [./k]\nmounts:\n  /work/CANARYmount: /work/CANARYmount\n"+
		"workspace: ~/CANARYtilde\nbindings:\n  "+filepath.ToSlash(filepath.Join(f.home, "CANARYtilde"))+": {apiKey: {domains: [x.test]}}\n"+
		"lifecycle:\n  initialize:\n    - name: Open file:///work/CANARYmount/src\n      command: echo\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "CANARY") {
		t.Errorf("strict output repeats a hidden path:\n%s", out)
	}
	referencesResolve(t, p)
}

func TestStrictHidesACredentialPhaseAKitArgumentSets(t *testing.T) {
	t.Parallel()
	// Arrange: a credential whose phase a kit argument sets, injecting
	// into a domain the kit's network policy does not allow.
	f := newFixture(t)
	f.write(t, "k/k.yaml", "schemaVersion: \"3\"\nkind: mixin\nargs:\n  p: {default: install}\ncapabilities:\n"+
		"  - type: com.docker.sandbox/credential@1\n    config:\n      service: example\n      phase: \"${{ kit.args.p }}\"\n"+
		"      apiKey: {name: EXAMPLE_TOKEN, inject: [{domain: api.example.com, header: Authorization}]}\n")
	f.write(t, "sbxenv.yaml", minimal+"kits: [./k]\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	d := requireDiag(t, p, "CREDENTIAL_INJECT_NOT_ALLOWED", sbxenv.LevelError)
	if strings.Contains(d.Message, "install") {
		t.Errorf("message %q names the phase the argument set", d.Message)
	}
}

func TestStrictHidesTheDirectoryOfARelativeKitOutsideTheProject(t *testing.T) {
	t.Parallel()
	// Arrange: a kit beside the project, named relatively, whose absolute
	// descriptor path a lifecycle name repeats.
	f := newFixture(t)
	f.write(t, "../CANARYshared/kit/kit.yaml", "schemaVersion: \"3\"\nkind: mixin\n")
	abs := filepath.ToSlash(filepath.Join(f.home, "CANARYshared", "kit", "kit.yaml"))
	f.write(t, "sbxenv.yaml", minimal+"kits: [../CANARYshared/kit]\nlifecycle:\n  initialize:\n    - name: Check "+abs+"\n      command: echo\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	it := item(t, p, "lifecycle.initialize[0]")
	if name, _ := field(it, "name"); name != "Check <redacted>/kit.yaml" {
		t.Errorf("lifecycle name %q: the kit directory is hidden", name)
	}
}

func TestStrictHidesWhatChecksDeriveFromHiddenValues(t *testing.T) {
	t.Parallel()
	// Arrange: a workspace that cleans to a directory a target repeats, a
	// template tag an argument sets, and two mounts whose IDs the scrub
	// makes alike, so their messages must follow the renumbering.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"args:\n  project: {}\n  tag: {}\n"+
		"workspace: \"/work/staging/../${{ env.args.project }}\"\n"+
		"additionalWorkspaces:\n  - {path: /work/other, target: /work/PrivateCANARY/assets}\n"+
		"sandboxOptions:\n  template: \"registry.example/image:${{ env.args.tag }}\"\n"+
		"mounts:\n  /work/one: /work/one\n  /work/two: /work/two\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{EnvArgs: []string{"project=PrivateCANARY", "tag=dev-TagCANARY"}}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "CANARY") {
		t.Errorf("strict output shows what a check derived:\n%s", out)
	}
	requireDiag(t, p, "PULL_ALWAYS_DEV", sbxenv.LevelWarning)
	if len(diags(p, "MOUNT_TARGET_UNKNOWN")) != 2 {
		t.Errorf("want two MOUNT_TARGET_UNKNOWN: the case does not reach the renumbering it tests")
	}
	for _, d := range diags(p, "MOUNT_TARGET_UNKNOWN") {
		if !strings.HasPrefix(d.Message, d.ItemID+" ") {
			t.Errorf("message %q does not name its item %s", d.Message, d.ItemID)
		}
	}
	referencesResolve(t, p)
}

func TestStrictScrubCoversOtherSpellingsAndKeepsFileNames(t *testing.T) {
	t.Parallel()
	// Arrange: a UNC workspace repeated with backslashes, the workspace as
	// a field name after an index, and a file named like the directory.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"workspace: //server/share/CANARYunc\n"+
		"lifecycle:\n  initialize:\n    - name: 'Copy \\\\server\\share\\CANARYunc'\n      command: echo\n"+
		"additionalWorkspaces:\n  - path: /work/CANARYfield\n"+
		"ports:\n  - {sandbox: 80, /work/CANARYfield: x}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "CANARY") {
		t.Errorf("strict output repeats a hidden path:\n%s", out)
	}
}

func TestStrictKeepsTheNameOfAFileNamedLikeItsDirectory(t *testing.T) {
	t.Parallel()
	// Arrange: /work/work.yaml, whose name repeats the hidden directory's.
	layers := []sbxenv.LayerInput{{Path: "/work/work.yaml", Content: []byte(minimal), Kind: sbxenv.LayerEnv}}

	// Act
	p, err := sbxenv.Resolve(layers, sbxenv.ResolveOptions{ProjectDir: "/work", HomeDir: "/work/home"})
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	if got := p.Meta.Sources[0].Path; got != "<redacted>/work.yaml" {
		t.Errorf("source %q, want the file name kept", got)
	}
}

func TestStrictHidesALocalKitDirectoryWithoutAKitLoader(t *testing.T) {
	t.Parallel()
	// Arrange: no kit loader, and a lifecycle name that repeats the
	// absolute directory of a kit beside the project.
	f := newFixture(t)
	abs := filepath.ToSlash(filepath.Join(f.home, "CANARYshared", "kit"))
	f.write(t, "sbxenv.yaml", minimal+"kits: [../CANARYshared/kit]\nlifecycle:\n  initialize:\n    - name: Check "+abs+"\n      command: echo\n")
	res, err := loader.Load(loader.Request{Paths: []string{"."}, WorkDir: f.proj, HomeDir: f.home})
	if err != nil {
		t.Fatal(err)
	}

	// Act
	p, err := sbxenv.Resolve(res.Layers, sbxenv.ResolveOptions{ProjectDir: f.proj, HomeDir: f.home})
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	if name, _ := field(item(t, p, "lifecycle.initialize[0]"), "name"); name != "Check <redacted>" {
		t.Errorf("lifecycle name %q: the kit directory is hidden", name)
	}
}

func TestStrictNeverScrubsAWordACleanedPathLeaves(t *testing.T) {
	t.Parallel()
	// Arrange: a workspace that cleans to the bare word "warning", and a
	// port that raises a warning.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"workspace: ~/../warning\nports:\n  - {sandbox: 80, hostIP: 0.0.0.0}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}})

	// Assert
	requireDiag(t, p, "PORT_ALL_INTERFACES", sbxenv.LevelWarning)
	if p.Summary.Warnings == 0 {
		t.Error("the summary counts no warnings, so --fail-on=warning would pass")
	}
}

func TestStrictHidesACleanedWindowsPath(t *testing.T) {
	t.Parallel()
	// Arrange: a Windows workspace that cleans to a directory a target
	// repeats with backslashes.
	f := newFixture(t)
	f.write(t, "sbxenv.yaml", minimal+"args:\n  project: {}\n"+
		"workspace: 'C:\\projects\\staging\\..\\${{ env.args.project }}'\n"+
		"additionalWorkspaces:\n  - {path: /work/other, target: 'C:\\projects\\WinCANARY\\assets'}\n")

	// Act
	p := f.resolve(t, run{paths: []string{"."}, opts: sbxenv.ResolveOptions{EnvArgs: []string{"project=WinCANARY"}}})

	// Assert
	if out := toJSON(t, p); strings.Contains(out, "CANARY") {
		t.Errorf("strict output shows the cleaned path:\n%s", out)
	}
	referencesResolve(t, p)
}
