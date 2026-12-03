//declscope:shared // redact.go is the redaction layer: every builder formats display strings through it
package sbxenv

import (
	"cmp"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// redactor is the only way values enter a Plan. Every builder in this
// package formats display strings through it, so forgetting to redact a
// field means forgetting to copy it at all.
type redactor struct {
	mode Redaction
	// homes holds every spelling of $HOME, longest first.
	//
	//declscope:private // only the redactor's own methods match homes
	homes []string
	// hidden holds the host paths strict mode hid where it showed them,
	// for scrub.
	//
	//declscope:private // filled by hidePath, read by scrub
	hidden []string
}

func newRedactor(mode Redaction, home string, aliases []string) *redactor {
	if mode == "" {
		mode = RedactStrict
	}
	r := &redactor{mode: mode}
	seen := map[string]bool{}
	for _, h := range append([]string{home}, aliases...) {
		h = strings.TrimRight(h, `/\`)
		for _, v := range []string{h, strings.ReplaceAll(h, `\`, `/`)} {
			if len(v) >= 2 && !seen[v] {
				seen[v] = true
				r.homes = append(r.homes, v)
			}
		}
	}
	sort.Slice(r.homes, func(i, j int) bool { return len(r.homes[i]) > len(r.homes[j]) })
	return r
}

// redactedText replaces a hidden value.
const redactedText = "<redacted>"

// hidePath records a host path strict mode hides, so scrub can remove it
// from text that reached it some other way (a diagnostic built from a
// resolved value, a description that repeats it). Only absolute paths are
// recorded, in each spelling text can give them (one under $HOME also as
// ~/proj);
// the root of a drive is too short to be told from the plan's own text.
// Argument values are not: they can be any word, such as a level or a key
// the plan uses, so they are hidden where they are shown instead.
func (r *redactor) hidePath(s string) {
	if s = strings.TrimRight(s, `/\`); !r.strict() || len(s) < 4 || !isAbsRef(s) {
		return
	}
	for _, v := range []string{s, strings.ReplaceAll(s, `\`, "/")} {
		r.hidden = append(r.hidden, v)
		if short := r.path(v); short != v && len(short) >= 3 {
			r.hidden = append(r.hidden, short)
		}
	}
}

// scrubText removes every recorded value from s, longest first.
func (r *redactor) scrubText(s string) string {
	for _, h := range r.hidden {
		s = strings.ReplaceAll(s, h, redactedText)
	}
	return s
}

// scrub removes every recorded value from the strings v points to, but
// the static documentation. Values enter the plan through the redactor's
// display forms; this is the last guard for text built from a resolved
// value instead. With idsOnly it rewrites only ItemID fields, for a
// structure that keeps resolved values but names the plan's items.
func (r *redactor) scrub(v any, idsOnly bool) {
	if !r.strict() || len(r.hidden) == 0 {
		return
	}
	// Longest first, so a path is replaced before its parent; equal ones
	// sort together, so Compact drops every repeat.
	slices.SortFunc(r.hidden, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b))
	})
	r.hidden = slices.Compact(r.hidden)
	r.scrubValue(reflect.ValueOf(v), idsOnly)
}

//declscope:private // the walk behind scrub
func (r *redactor) scrubValue(v reflect.Value, idsOnly bool) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			r.scrubValue(v.Elem(), idsOnly)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			switch {
			case !f.IsExported() || f.Name == "Doc":
			case f.Name == "ItemID" && f.Type.Kind() == reflect.String:
				r.scrubValue(v.Field(i), false)
			default:
				r.scrubValue(v.Field(i), idsOnly)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			r.scrubValue(v.Index(i), idsOnly)
		}
	case reflect.String:
		if v.CanSet() && !idsOnly {
			v.SetString(r.scrubText(v.String()))
		}
	}
}

func (r *redactor) strict() bool { return r.mode == RedactStrict }

// path shortens $HOME to ~ wherever a path starts with it.
func (r *redactor) path(s string) string {
	for _, h := range r.homes {
		s = replaceHome(s, h)
	}
	return s
}

// replaceHome replaces home only where it is a whole leading path: at the
// start of s or after a separator such as space, '=', or ':', and followed
// by the end, '/', or '\'. "/private/home/al/x" and "/home/alice" stay.
//
//declscope:private // the matching rule behind path
func replaceHome(s, home string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, home)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(home)
		startOK := i == 0 || strings.ContainsRune(" \t\n\"'=:,;([{<@", rune(s[i-1]))
		endOK := end == len(s) || s[end] == '/' || s[end] == '\\'
		if !startOK || !endOK {
			b.WriteString(s[:i+1])
			s = s[i+1:]
			continue
		}
		b.WriteString(s[:i])
		b.WriteString("~")
		s = s[end:]
	}
}

// hostPath is a directory or file on the host (a workspace, a mount, the
// project directory). Strict mode hides it: its parts can name the person
// or their projects.
func (r *redactor) hostPath(s string) string {
	if r.strict() && s != "" {
		r.hidePath(s)
		return redactedText
	}
	return r.path(s)
}

// file is a file sbxray read (an environment file, a kit descriptor, an
// args file). Strict mode keeps only its name, which tells the layers apart.
func (r *redactor) file(s string) string {
	if r.strict() {
		return RedactFile(s)
	}
	return r.path(s)
}

// RedactFile keeps only the name of a file: <redacted>/sbxenv.yaml.
func RedactFile(s string) string {
	if s == "" {
		return ""
	}
	return redactedText + "/" + s[strings.LastIndexAny(s, `/\`)+1:]
}

// text is free text that may embed paths (descriptions, kit references).
func (r *redactor) text(s string) string { return r.path(s) }

// value is an environment variable, argument, or other user-chosen value.
func (r *redactor) value(s string) string {
	if r.strict() {
		if s == "" {
			return ""
		}
		return "<redacted>"
	}
	return r.path(s)
}

// command is host or sandbox command text, which can embed tokens.
func (r *redactor) command(s string) string {
	if r.strict() {
		if s == "" {
			return ""
		}
		return "<redacted command>"
	}
	return r.path(s)
}

// secretRef formats a vault reference. Strict mode keeps only the provider
// and the kind of vault.
func (r *redactor) secretRef(ref string) string {
	if !r.strict() {
		return r.path(ref)
	}
	scheme, rest, ok := strings.Cut(ref, "://")
	if !ok {
		return "<redacted reference>"
	}
	scheme = strings.ToLower(scheme)
	switch scheme {
	case "op":
		vault, _, _ := strings.Cut(rest, "/")
		return "op://<" + vaultKind(vault) + " vault>/…"
	default:
		if !isSimpleToken(scheme) {
			return "<redacted reference>"
		}
		return scheme + "://<redacted>"
	}
}

//declscope:private // part of secretRef
func vaultKind(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "private", "personal", "employee", "my vault":
		return "personal"
	case "":
		return "unknown"
	}
	return "shared"
}

//declscope:private // part of secretRef
func isSimpleToken(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '+') {
			return false
		}
	}
	return true
}

// exprRefRe matches expression bodies that are reference names, such as
// env.args.NAME or kit.env.HOME. Names are structure, not values.
//
//declscope:private // part of expr
var exprRefRe = regexp.MustCompile(`^(env|kit)(\.[A-Za-z_][A-Za-z0-9_-]*)+$`)

// expr formats the body of a ${{ ... }} expression for a message. Strict
// mode shows only reference names; anything else may be a value.
func (r *redactor) expr(body string) string {
	if r.strict() && !exprRefRe.MatchString(body) {
		return "<redacted>"
	}
	return r.text(body)
}

// userinfoRe matches "user:secret@" right after an optional scheme.
//
//declscope:private // part of stripUserinfo
var userinfoRe = regexp.MustCompile(`^((?:[A-Za-z][A-Za-z0-9+.-]*://)?)[^/@\s]*:[^/@\s]*@`)

// stripUserinfo removes credentials from a URL-like reference. A bare user
// name such as git@ carries no secret and is kept.
func stripUserinfo(s string) string {
	return userinfoRe.ReplaceAllString(s, "${1}<credentials>@")
}

// kitRef formats a kit or image reference: $HOME shortened and any
// credentials in a URL authority removed, in every mode.
func (r *redactor) kitRef(s string) string { return r.path(stripUserinfo(s)) }

// literalSecret never returns the value.
func (r *redactor) literalSecret() string { return "<literal value hidden>" }

// ShortenHome rewrites every leading occurrence of a home directory
// spelling in s to ~, with the same path-boundary rules the Plan uses.
func ShortenHome(s string, home string, aliases ...string) string {
	return newRedactor(RedactHome, home, aliases).path(s)
}
