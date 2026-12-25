package disk

import "testing"

func TestParseMountsAndKinds(t *testing.T) {
	t.Parallel()
	const info = `20 1 0:99 / / rw - virtiofs host rw
21 1 0:35 / / rw,relatime shared:1 - overlay overlay rw,lowerdir=/a
22 21 254:48 / /var/lib/docker rw - ext4 /dev/vdd rw
23 21 0:40 /secret/project /work/my\040app rw - virtiofs bind-1 rw
24 21 0:41 / /tmp rw - tmpfs tmpfs rw
25 21 254:64 / /data rw - ext4 /dev/vde rw
broken line
26 21 0:42 / /short -
`
	want := []struct {
		point string
		kind  Kind
	}{{"/", GuestRoot}, {"/var/lib/docker", GuestDocker}, {"/work/my app", HostShared}, {"/tmp", ""}, {"/data", GuestVolume}}

	got := parseMounts(info)

	if len(got) != len(want) {
		t.Fatalf("mounts = %+v", got)
	}
	for i, w := range want {
		if m := got[i]; m.point != w.point || kindOf(m.point, m.fstype, m.source) != w.kind {
			t.Errorf("mount %d = %+v, want %+v", i, m, w)
		}
	}
	if k := kindOf("/", "virtiofs", "host"); k != HostShared {
		t.Errorf("a host share at / is %q", k)
	}
}

func TestCacheDir(t *testing.T) {
	t.Parallel()
	env := map[string]string{}
	w := Where{Home: "/h", Getenv: func(k string) string { return env[k] }}
	byID := map[string]cache{}
	for _, c := range caches {
		byID[c.id] = c
	}
	check := func(id, want string) {
		t.Helper()
		if got := cacheDir(byID[id], w); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	check("go-build", "/h/.cache/go-build")
	check("npm", "/h/.npm/_cacache")
	env["XDG_CACHE_HOME"], env["GOCACHE"], env["npm_config_cache"] = "/x", "off", "/n"
	check("go-build", "/x/go-build")
	check("npm", "/n/_cacache")
	env["GOCACHE"] = "/g"
	check("go-build", "/g")
	w.Home = ""
	check("go-mod", "")
	check("apt", "/var/cache/apt/archives")
}

func TestMeasureOutsideASandboxReadsNothing(t *testing.T) {
	t.Parallel()
	s := Measure(Where{Home: t.TempDir(), Getenv: func(string) string { return "" }})

	if s.Source != "none" || s.Problem == "" || len(s.Filesystems) != 0 || len(s.Caches) != 0 || !s.MeasuredAt.IsZero() {
		t.Errorf("snapshot = %+v", s)
	}
}
