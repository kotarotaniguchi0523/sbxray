package disk

// cache is a directory a tool fills with data it can fetch or build again,
// and the tool's own documented command that empties it. Nothing else is
// ever offered for cleanup: databases, volumes, sessions, and work in
// progress have no entry here.
//
//declscope:shared // measure.go sizes the caches, diagnose.go and snapshot.go name them
type cache struct {
	id string
	// label, command, caution, and source are what the report shows; the
	// directory itself is never shown.
	label, command, caution, source string
	// env names a variable holding the directory (joined with envSub);
	// otherwise it is dir, under $HOME unless absolute. An xdg directory
	// is under $XDG_CACHE_HOME when that is set.
	env, envSub, dir string
	xdg              bool
}

//declscope:shared // the catalogue measure.go, diagnose.go, and snapshot.go read
var caches = []cache{
	{id: "go-build", label: "Go のビルドキャッシュ", command: "go clean -cache",
		caution: "次のビルドで作り直すため、そのビルドは遅くなります。", source: "https://pkg.go.dev/cmd/go#hdr-Build_and_test_caching",
		env: "GOCACHE", dir: "go-build", xdg: true},
	{id: "go-mod", label: "Go のモジュールキャッシュ", command: "go clean -modcache",
		caution: "次のビルドでダウンロードし直します。ネットワークが要ります。", source: "https://pkg.go.dev/cmd/go#hdr-Remove_object_files_and_cached_files",
		env: "GOMODCACHE", dir: "go/pkg/mod"},
	{id: "npm", label: "npm のキャッシュ", command: "npm cache clean --force",
		caution: "次のインストールでダウンロードし直します。ネットワークが要ります。", source: "https://docs.npmjs.com/cli/v11/commands/npm-cache/",
		env: "npm_config_cache", envSub: "_cacache", dir: ".npm/_cacache"},
	{id: "pip", label: "pip のキャッシュ", command: "python3 -m pip cache purge",
		caution: "次のインストールでダウンロードし直します。ネットワークが要ります。", source: "https://pip.pypa.io/en/stable/cli/pip_cache/",
		env: "PIP_CACHE_DIR", dir: "pip", xdg: true},
	{id: "uv", label: "uv のキャッシュ", command: "uv cache clean",
		caution: "次のインストールでダウンロードし直します。使われていない分だけを消すなら uv cache prune です。", source: "https://docs.astral.sh/uv/concepts/cache/",
		env: "UV_CACHE_DIR", dir: "uv", xdg: true},
	{id: "apt", label: "apt のダウンロード済みパッケージ", command: "sudo apt-get clean",
		caution: "インストール済みのパッケージは消えません。", source: "https://manpages.debian.org/trixie/apt/apt-get.8.en.html",
		dir: "/var/cache/apt/archives"},
}
