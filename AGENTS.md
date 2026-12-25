# AGENTS.md: sbxray の作業ルール

このリポジトリは **Public** です。設計は [`DESIGN.md`](DESIGN.md)、使い方は [`README.md`](README.md)（日本語版: [`README.ja.md`](README.ja.md)）にあります。このファイルにはエージェント（Claude Code / Codex など）が守るルールだけを書きます。

## してはいけないこと

- **個人名、`/Users/<user>` のような実際のパス、トークンや鍵などの秘密をコミットしない。** テストの入力は一時ディレクトリに作り、例に使うパスは `~/…` か `/work/…` にする。
- **`sbx secret ls --json` の `secrets[].secret` フィールドを読まない・表示しない。** 読み込み用の構造体にこのフィールドを作らない（`internal/live/snapshot.go`）。
- **sbx の状態を変えるコマンドを実行しない。** 実行してよいのはこの節の最後の表にあるコマンドに `--json --no-input` を付けたものだけ。
- **公式ドキュメントや一次資料で確かめられないことを書かない。** 公式の見解（`pkg/sbxenv/docs_ja.go`）と OWASP の項目（`pkg/sbxenv/external_ja.go`）は、出典の節と項目の番号を `pkg/sbxenv/testdata/` の確認済みの一覧に足してから載せる。テストがこの一覧と照合する。
- **Homebrew を使わない。** ツールは `mise.toml`（または Nix）で宣言して入れる。

<!-- ::sbx-commands -->

| コマンド | 説明 |
|---|---|
| `sbx ls` | sandbox の一覧（エージェント・マウント・ポート・状態） |
| `sbx policy ls` | sandbox の通信ルール |
| `sbx secret ls` | 登録済みシークレットの名前（値は読まない） |
| `sbx mcp ls` | 登録済みの MCP サーバー |

<!-- ::end -->

## CLI・内蔵 Skills・ドキュメントの規約

- **CLI の出力は英語、TUI は日本語で統一する。** `help` / `describe` / `skills` / exit 2 エラー（`code`, `message`, `next_step`, `candidates`）は英語で出力し、CLI の JSON 出力は `SetEscapeHTML(false)` を使う。TUI の画面表示・エラー・解説は日本語で統一し、ターゲット固有エラーや `--live` エラーが画面切替で隠れないようにする。
- **サブコマンドは Noun-Verb 記法（`sbxray <noun> <verb>`）を基本とする**（例: `sbxray skills list` / `sbxray skills get <name>`）。
- **CLI の契約は 1 か所で宣言し、文書は生成する。** フラグ・サブコマンド・終了コードは `cmd/sbxray/contract.go`（コマンド固有のフラグは各コマンドのファイル）だけで宣言する。解析・`help`・`describe` はこの宣言を使う。文書に同じ内容を書き写さず、`::flags{command="disk"}` のような部品（`cmd/sbxray/components.go`）を置く。Skills の部品は `skills get` が表示のたびに置き換える。README・`AGENTS.md`・`DESIGN.md` の部品（`<!-- ::名前 -->` から `<!-- ::end -->` まで。TUI の画像、使用例、版のバッジ、タスクの一覧も含む）は `mise run generate` で描き直す（コミット時のフックも描き直してステージし、PR では `relock.yml` が描き直して push する）。使用例は `cmd/sbxray/examples.go` に、タスクの説明は `mise.toml` に書く。新しいコマンド・画面・キーを文書に載せるときも必ず部品を使い、スクリーンショットを手で作らない。手で書く説明や例は、変更に合わせて `README.md`（英語）、`README.ja.md`（日本語）、`cmd/sbxray/skills/*.md` で揃える。
- **README と Skills は簡潔に保つ。** 利用者とエージェントに必要な情報だけに絞り、ライブラリとしての使い方・リポジトリ運用ルール・過剰な内部説明は書かない。

## 許可リストと静的なルール

部品にできないルールは `internal/rules` のテストが止める（コミット時のフック、`mise run lint`、CI で動く）。新しいルールを文章で足すときは、部品にできるか、ここで検査できるかを先に考える。

- **実行してよい sbx のコマンド**は `internal/live/commands.go` の一覧だけ。`ExecRunner` が一覧にないコマンドを実行前に断る。
- **本体のコードが OS に対して呼んでよい関数**は `internal/rules/code_test.go` の `allowedCalls` だけ。書き込み・削除・通信・別プロセスの起動は一覧にない。
- **許可リストは自動では更新されない。** 検査を通すために項目を足さず、足す理由を利用者に示して確認を取る。

## 版の固定と更新

ツール・Actions・Go モジュール・nixpkgs は版を完全固定し、公開から 2 日以上たった版を PR 経由でのみ更新する。手で lock を作り直すときは次を使う。

- `mise.toml` を変えたら `tools/ci/mise-lock.sh --write`、`go.mod` / `go.sum` を変えたら `tools/ci/vendor-hash.sh --write` を実行する（CI はどちらも `--check` で確かめる）。
- `nix flake update` は使わない。`flake.lock` は `tools/ci/flake-lock-update.sh`（公開から 2 日以上たったコミットだけを使う）で更新する。
- 新しいトップレベルファイルやディレクトリを追加したら、`tools/ci/select-checks.py` の分類も確認する。

## 変更の前後に確かめること

<!-- ::tasks -->

| タスク | 説明 |
|---|---|
| `mise run test` | 単体テスト（競合の検出つき） |
| `mise run generate` | CLI の宣言・例・TUI・タスクを変えたら。文書の表、画像、ヘルプの見本を描き直す（コミット時のフックと CI も実行する） |
| `mise run generate:reports` | memory / disk のレポートの表示を変えたら。見本を更新するので、差分を目で確かめる |
| `mise run mutation` | internal/parser を変えたら。Gremlins で検出率・網羅率 100% を確かめる |
| `mise run build` | いまの環境向けの静的ビルド |
| `mise run e2e` | 画面を変えたら。実際の端末（PTY）で TUI を動かす（`UPDATE_SNAPSHOTS=1` で見本を更新） |
| `mise run lint` | gofmt、go vet、declscope、リポジトリのルール（`internal/rules`） |
| `mise run lint:actions` | workflow を変えたら。jactionlint と sisakulint |
| `mise run audit` | 依存の監査（govulncheck、SBOM、uzomuzo） |
| `mise run snapshot` | 公開せずにリリース用のアーカイブを作る（GoReleaser） |

<!-- ::end -->

hk のフック（`hk install`）が commit と push のたびに betterleaks・gofmt・go vet・テストを実行する。フックを `--no-verify` で飛ばさない。

## コミットと公開

- コミットメッセージは英語の Conventional Commits（`feat:` `fix:` `build:` `ci:` `docs:` …）で書く。PR は squash でマージするので、PR のタイトルもこの形にする。release-please がこの種類から次の版（1.0.0 までは `feat` と破壊的変更で minor、`fix` で patch）と `CHANGELOG.md` を決める。
- リリースは、release-please が開く PR（`chore(main): release x.y.z`）をマージして出す。この PR の CI は承認待ちで作られるので、PR の **Approve workflows to run** で走らせる。マージするとタグと Release が作られ、`release.yml` がタグの上でビルド・署名・アップロードをする。Release ができたのに `release.yml` が動かなかったときは、release-please ワークフローの失敗した `publish` ジョブを再実行する。`publish` が動いていなければ、利用者の確認を取ってから `gh workflow run release.yml --ref vX.Y.Z` をそのタグで実行する（release-please のジョブを再実行しても、新しい Release はないとみなされて起動しない）。公開した版は取り消しにくいので、マージの前に利用者の確認を取る。外部の人（本人とボット以外）の PR が入ると、`tools/ci/credit-contributors.py` がリリース PR の本文と `CHANGELOG.md` に「コントリビューター」の節を足す。手で書き足さない（release-please が作り直すと消える）。タグ（`v*`）を手で push しない。署名は必ず `release.yml` からタグの上で行う（署名者が変わると、署名者を固定した利用者はその版を受け付けない）。
