<div align="center">

# sbxray

**Docker Sandboxes（`sbxenv.yaml`）の X 線検査ツール**<br>
sandbox を起動する前に、最終設定・セキュリティ境界・出典・実体とのズレを可視化します。

[English](README.md) | **日本語**

[![CI](https://img.shields.io/github/actions/workflow/status/kotarotaniguchi0523/sbxray/ci.yml?branch=main&style=flat-square&label=CI)](https://github.com/kotarotaniguchi0523/sbxray/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/kotarotaniguchi0523/sbxray?style=flat-square)](https://github.com/kotarotaniguchi0523/sbxray/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue?style=flat-square)](LICENSE)

<!-- ::badges -->

[![Go](https://img.shields.io/badge/Go-1.27.5-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![Target sbx](https://img.shields.io/badge/sbx-v0.54.0-2496ED?style=flat-square&logo=docker&logoColor=white)](.github/sbx-version)

<!-- ::end -->

</div>

---

**sbxray** は Docker Sandboxes（`sbx`）の環境ファイル `sbxenv*.yaml` とローカルの kit（`./kits/*`）を完全にオフラインで静的解析するツールです。sandbox を起動せず、Docker や `sbx` デーモンが止まっていても動作します。

- レイヤー結合と出典の追跡: 複数の `sbxenv*.yaml` を重ねた最終設定と、各値の `file:line`・kit 経路を可視化。
- セキュリティ境界の分析: ホスト実行・RW マウント・外向き通信・資格情報・SSH エージェント・ポート公開を一覧化。「安全」と誤認させる緑色は使いません。
- 稼働中 sandbox とのズレ検出: 読み取り専用の `sbx` コマンドだけで実体と比較。シークレットの値は一切取得しません。
- 単一静的バイナリ: 対話 TUI、テキスト、値を厳しく伏せた JSON（`--json`）で出力。

<!-- ::screen{name="overview"} -->

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/tui-overview-dark.svg">
  <img alt="sbxray の TUI：概要（宣言と稼働中の sandbox の照合）" src="docs/images/tui-overview-light.svg">
</picture>

<!-- ::end -->

<!-- ::screen{name="risk"} -->

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/tui-risk-dark.svg">
  <img alt="sbxray の TUI：リスク一覧とズレの詳細" src="docs/images/tui-risk-light.svg">
</picture>

<!-- ::end -->

> [!NOTE]
> 静的解析の範囲外（リモート kit、`:dev` テンプレート、ホスト共通ポリシー、未知の capability）は `--text` / `--json` の **Coverage** に毎回出力されます。TUI では、ファイルが指しているもの（リモート kit、`:dev` テンプレート、未知の capability）を `4 ファイル` に `未展開` として表示し、どの実行にも共通する前提（ホスト共通ポリシー、組み込みのエージェント、保存済みのシークレット）はヘルプ（`?`）で説明します。

## インストール

### mise（おすすめ）

```sh
mise use -g packslip:github.com/kotarotaniguchi0523/sbxray
```

Sigstore keyless 署名（`packslip.sigstore.json`）とダイジェストを自動で検証します。署名者を最初から固定するときは次のコマンドを使います。

```sh
packslip install github.com/kotarotaniguchi0523/sbxray --pin ps1_q5dhguvg3md2hsfxcizfdued7a
```

### Nix / Go / 手動ダウンロード

```sh
# Nix（macOS / Linux）
nix run github:kotarotaniguchi0523/sbxray -- --version

# Go
go install github.com/kotarotaniguchi0523/sbxray/cmd/sbxray@latest
```

macOS・Windows（`amd64` / `arm64`）向けの `tar.gz` アーカイブは [GitHub Releases](https://github.com/kotarotaniguchi0523/sbxray/releases) から取得できます（SHA-256 チェックサム・build provenance 付き）。

## 使い方

パスとフラグは `sbx env create` と同じ形式です。ディレクトリを渡すと `<dir>/sbxenv.yaml` を読み込み、右に並べたファイルほど優先されます。

<!-- ::examples{command="help"} -->

```sh
# 対話 TUI（./sbxenv.yaml、~/.sbxenv.yaml、稼働中の sandbox を自動で探す）
sbxray

# 複数のファイルを重ねる（右が優先）
sbxray base.sbxenv.yaml local.sbxenv.yaml --env-arg workspace=./app

# CI ゲート：警告かエラーがあれば終了コード 1
sbxray . --text --fail-on=warning

# 値を厳しく伏せた JSON
sbxray . --json > plan.json

# 稼働中の sandbox とのズレも含める（読み取り専用）
sbxray . --json --live
```

<!-- ::end -->

<!-- ::flags -->

| フラグ | 説明 |
|---|---|
| `--json` | `schemaVersion` "1" の JSON IR を出力（値を厳しく伏せる） |
| `--text` | テキストで出力（端末でないときの既定） |
| `--redact` | TUI と `--text` でも値を厳しく伏せる |
| `--fail-on LEVEL` | この基準に達したら終了コード 1: none, warning, error, critical, high, medium, low（既定は none） |
| `--live` | 既存の sandbox と比較（読み取り専用） |
| `--offline` | `sbx` を実行しない（パスの指定・`--text`・`--json` のときの既定） |
| `--env-arg NAME=VALUE` | 環境引数。ファイルより優先（複数指定可） |
| `--env-args-file FILE` | `NAME=VALUE` の行を並べた環境引数のファイル。後ろのファイルが優先（複数指定可） |
| `--kit-arg [KIT.]NAME=VALUE` | kit 引数の上書き（複数指定可） |
| `--kit-args-file FILE` | kit 引数の行を並べたファイル（複数指定可） |
| `--name NAME` | sandbox の名前の上書き |
| `--clone[=true\|false]` | `workspace.clone` の上書き |
| `--skip-host-commands` | ライフサイクルとローカル MCP のコマンドを実行しないものとして扱う |
| `--cloud` | `sbx --cloud` の制約で検証 |
| `--ttl DURATION` | クラウドでの有効期限（`--cloud` と使う） |
| `--on-timeout ACTION` | 有効期限が切れたときの動作（`--cloud` と使う）: stop, restart, delete |
| `--version` | バージョン・IR スキーマ・対象の `sbx` を表示 |
| `-h, --help` | ヘルプを表示 |

<!-- ::end -->

<!-- ::exit-codes -->

終了コード: `0` 正常、`1` `--fail-on` の基準に到達、`2` 引数の誤りか解析の失敗。

<!-- ::end -->

### コマンド

<!-- ::commands -->

| コマンド | 説明 |
|---|---|
| `sbxray help [command]` | 全体か 1 つのコマンドのヘルプを表示 |
| `sbxray describe [command] [--json]` | コマンドとフラグの仕様を JSON で表示 |
| `sbxray skills [list] [--json]` | 内蔵スキルの一覧を表示 |
| `sbxray skills get <name> [--full]` | 内蔵スキルを表示 |
| `sbxray memory diagnose [flags]` | 複数の sandbox のメモリの逼迫を診断（読み取り専用） |
| `sbxray disk diagnose [flags]` | sandbox 自身のディスクの逼迫を診断（読み取り専用） |

<!-- ::end -->

## TUI

<!-- ::views -->

| 画面 | 説明 |
|---|---|
| `1 概要` | 構成の申告書。ファイルの宣言と、稼働中なら `sbx` の実体を並べ、違うところに印を付ける |
| `2 リスク` | 実体とのズレ・診断・リスク項目の順に区分し、各区分の中を深刻度順に表示 |
| `3 設定` | 全項目の一覧（`g` でレイヤー別 / 境界別 / kit 別に切り替え） |
| `4 ファイル` | 入力ファイルと kit の一覧（SHA-256・未展開リモートの表示） |

<!-- ::end -->

行の印は左端に 1 つだけです（`✗` 高、`!` 中）。境界の目印の一覧は詳細ペインに出ます。色は端末の 16 色だけを使うので明るい背景でも暗い背景でも読め、印は記号なので色がなくても意味が伝わります。

詳細ペインでは公式ドキュメントの見解、OWASP 等の外部基準、sbxray 独自の境界判定、上書き履歴、`file:line` の出典を日本語で表示します。マウス操作・`NO_COLOR` に対応しています。

<!-- ::keys -->

| キー | 説明 |
|---|---|
| `1` `2` `3` `4` `[` `]` | 画面切替（概要 / リスク / 設定 / ファイル） |
| `<` `>` `s` | 対象の sandbox を切替 / 一覧から選ぶ（対象が複数のとき） |
| `j` `k` `↑` `↓` | 移動（詳細ペインではスクロール） |
| `h` `l` | ペイン移動（狭い画面では戻る / 詳細） |
| `Enter` `Esc` | 詳細を開く（概要では詳細へ移動）/ 戻る・検索解除 |
| `g` | 設定のグループ切替（層別 / 境界別 / kit別） |
| `f` | レイヤー絞り込み（入力ファイル・kit を順に切替） |
| `/` | 検索（Enter で確定、Esc で解除） |
| `?` | このヘルプ（j / k でスクロール、ほかのキーで閉じる） |
| `q` | 終了（1 行要約を出力） |

<!-- ::end -->

## 稼働中 sandbox との比較と値の伏せ方

- 読み取り専用のライブ比較: 引数なしで端末実行（または `--live` 指定）すると、下の表にある読み取り専用の `sbx` コマンドだけを `--json --no-input` 付きで実行して実体を取得し、エージェント・マウント・ポート・通信ポリシー・シークレット登録・MCP のズレを表示します。シークレットの値は一切読み取りません。
- 厳格な値の伏せ方: シークレットの値や URL 埋め込み認証情報は全モードで出力しません。`--json` と `--redact` では env 値・引数（展開先を含む）・コマンド本文・`op://` 詳細・URL パス/クエリも伏せます。ホスト側のパス（プロジェクトのフォルダ・ワークスペース・マウント・絶対パスの Kit と、その Kit や `.` の Kit がフォルダから取る名前）は `<redacted>` に、読んだファイルはファイル名だけ（`<redacted>/sbxenv.yaml`。同じ名前が 2 つあれば `<redacted>#2/sbxenv.yaml` と番号を付けます）にします。`sbx` から読んだ値（名前・エージェント・パス・ポート・ホスト・シークレット名）も、伏せた引数を含みうるため `<redacted>` と表示します。ズレは種類ごとに残ります。制御文字・双方向制御文字は端末出力前にエスケープします。

`sbxray` は、次の表にない `sbx` コマンドの実行を拒否します。

<!-- ::sbx-commands -->

| コマンド | 説明 |
|---|---|
| `sbx ls` | sandbox の一覧（エージェント・マウント・ポート・状態） |
| `sbx policy ls` | sandbox の通信ルール |
| `sbx secret ls` | 登録済みシークレットの名前（値は読まない） |
| `sbx mcp ls` | 登録済みの MCP サーバー |

<!-- ::end -->

## メモリの診断

`sbxray memory diagnose` は、複数の sandbox でホストのメモリが足りなくなっていないかを読み取りだけで調べ、止める候補と上限を見直す候補を示します。sandbox を止めたり消したり、設定を変えたりはしません。

<!-- ::examples{command="memory"} -->

```sh
# 作業フォルダの宣言ファイルとホストだけを見る（sbx は実行しない）
sbxray memory diagnose

# 既存の sandbox も読む（sbx ls だけを実行）
sbxray memory diagnose --live

# 値を厳しく伏せた JSON
sbxray memory diagnose --json --live
```

<!-- ::end -->

次の 3 つは別のものとして分けて表示します。

- ホスト: 物理メモリ・スワップ・メモリ圧力（normal / warning / critical）です。macOS の sysctl（`hw.memsize`・`vm.swapusage`・`kern.memorystatus_vm_pressure_level`）から読みます。ほかの OS と sandbox の中では「不明」と表示します。
- 上限: 宣言ファイルの `sandboxOptions.memory` です。指定がないときは、公式の既定値（ホストのメモリの 50%、512 MiB〜32 GiB）から見込んだ値を、見込みと分かるように示します。宣言ファイルのない sandbox の上限は「不明」です。
- ゲスト内の使用量: sbx の一覧コマンドが返さないため、いつも「不明」です。各 sandbox の使用量は引数なしで `sbx` を実行したときのダッシュボードで見られます。

`--live` では、稼働中の sandbox を使っていない期間が長い順に止める候補として並べ、手で実行するための `sbx stop` を添えます。停止中の sandbox はメモリとは別にディスク整理の候補として示し、使用量を確かめるコマンド（`sbx df`・`sbx prune --dry-run`・`sbx template prune --dry-run`）を案内します。sbxray はこれらのコマンドを実行しません。

## ゲストのディスクの診断

`sbxray disk diagnose` は、sandbox 自身のルートディスクが足りなくなっていないかを読み取りだけで調べます。sandbox の `/` は[大きさが決まっている（既定で 20 GB）](https://docs.docker.com/ai/sandboxes/troubleshooting/#sandbox-runs-out-of-disk-space)ため、ホストに十分な空きがあっても先に埋まることがあります。

<!-- ::examples{command="disk"} -->

```sh
# sandbox の中で測る
sbxray disk diagnose

# ホストで見る：スナップショットを自分で取り（停止中の sandbox は sbx exec で起動する）、それを読む
sbx exec <sandbox-name> sh -c 'export LC_ALL=C
  df -PkT / /var/lib/docker; df -PiT / /var/lib/docker' > df.txt
sbxray disk diagnose --snapshot df.txt
```

<!-- ::end -->

ゲストのディスクの容量・空き・使用率・inode を表示します。ホストと共有しているディスクは分けて表示し、警告の対象にはしません。使用率 85% 以上を medium、95% 以上を high とし、`/` の空きが 1 GiB を切ったときも high とします（sbxray が決めた基準です）。読めなかった値は「不明」と表示します。

整理の候補は作り直すかダウンロードし直せるキャッシュ（Go・npm・pip・uv・apt）だけです。大きさと、手で実行するためのコマンドを示します。候補が出るのは、sandbox の中で sbxray が測ったときだけです。sbxray は何も消しません。データベース・Docker のボリューム・コミットしていない変更など、消してはいけないものも表示します。`--json` の出力はパスを含まず、`--snapshot` で読み直せます。

## コーディングエージェント向け（内蔵 Skills）

`sbxray` はバイナリ内にバージョン一致のドキュメントとワークフローを内蔵しています（Web 検索不要）。

<!-- ::examples{command="describe,skills"} -->

```sh
# コマンドとフラグの仕様を JSON で表示
sbxray describe

# 内蔵スキルの一覧を表示
sbxray skills list --json

# エージェント向けの基本ワークフローと JSON の読み方
sbxray skills get core

# 全フラグのリファレンスも含める
sbxray skills get core --full
```

<!-- ::end -->

エージェント環境へ配置できる軽量スタブ [`skills/sbxray/SKILL.md`](skills/sbxray/SKILL.md) も同梱しています。

## 開発

```sh
mise install
```

<!-- ::tasks{only="lint,test,generate,e2e"} -->

| タスク | 説明 |
|---|---|
| `mise run lint` | gofmt、go vet、declscope、リポジトリのルール（`internal/rules`） |
| `mise run test` | 単体テスト（競合の検出つき） |
| `mise run generate` | CLI の宣言・例・TUI・タスクを変えたら。文書の表、画像、ヘルプの見本を描き直す（コミット時のフックと CI も実行する） |
| `mise run e2e` | 画面を変えたら。実際の端末（PTY）で TUI を動かす（`UPDATE_SNAPSHOTS=1` で見本を更新） |

<!-- ::end -->

設計の詳細は [`DESIGN.md`](DESIGN.md)、開発・エージェント向けルールは [`AGENTS.md`](AGENTS.md) を参照してください。

## ライセンス

[MIT](LICENSE)
