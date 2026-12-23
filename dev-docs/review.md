# 品質保証とレビュー

最終更新: 2026-12-23 18:09 JST

品質を守る仕組みと、開発中に自分から行うレビューの決まり。書き方の決まりは `dev-docs/conventions.md`、テストの方針は `dev-docs/testing.md` にある。

## 全体の流れ

段階(`dev-docs/plan.md`)ごとに、次の順で進める。

1. **仕様書を書く**: `dev-docs/specs/<番号>-<名前>.md` を `dev-docs/specs/template.md` から作る。作るもの、ファイル、受け入れ条件、テストケース、その段階で決めることを書く。決めることは質問の形で利用者に聞く。
2. **仕様書の承認**: 利用者が承認するまで、実装を始めない。テストケースは、コードが仕様どおりかと、ちゃんと動くかを確かめるもの。決めた仕様(`concepts.md` などと仕様書)をもとに Claude が書き、ケースごとにどの仕様を確かめるかを書く(ひな形の表)。仕様で決まっていない曖昧なところ(期待する結果が仕様から決まらないもの)だけを、質問の形で利用者に聞き、答えを仕様の文書に書き足す。
3. **実装**: ブランチ(`サービス名/機能名`)を切って作る。編集のたびにハーネスが整形と lint を当てる。
4. **コミットの前の自己確認**: 下の「コミットの前」のチェック項目を確かめる。git の pre-commit が `task check:commit` を通す。
5. **レビュー**: 下の「レビューの通し方」で、正しさを確かめる。直しは 1 回にまとめ、残った細かい点は次の PR に回す。
6. **報告書**: 行ったテストとレビューを `dev-docs/reports/<番号>-<名前>.md` にまとめ、その PR に含める(ひな形は `dev-docs/reports/template.md`)。書くこと: 自動の確認の結果、受け入れ条件と確かめたテスト、壊して確かめたもの、攻撃して壊れたものと壊れなかったもの、指摘と対応、直さなかったもの、確かめていないこと。実際に行ったことだけを書き、動かしていないものを「通った」と書かない。`task test:list` でテストの一覧も作り直す。
7. **PR**: ブランチを push して PR を作る。CI がすべて通ることを確かめる。
8. **マージ**: 下の「レビューの通し方」を通し、指摘を直し、CI がすべて通ったら、Claude がマージしてよい(`gh pr merge --merge --match-head-commit`)。

## レビューの通し方

使う量(トークンと時間)を抑えるため、次の形にする。

- コードの PR ごとに `/code-review` を 1 回。強さは `low`、認証、秘密の値、削除に関わる PR は `medium`。対象は変更したファイルに絞り、文書、生成したファイル、テストは外す。直した所は自分で読んで確かめ、2 回目は通さない。
- 文書だけの PR には通さない。CI が通ればマージしてよい。
- 敵対的レビュー(複製の中で実際に壊しにいく)は、壊れると危ない所(認証、秘密の値、通信の制限、削除、状態の判断)の PR だけ。agent は 1 つ、15 分、狙いは 3 つまで。
- 4 観点の agent(下の「4 観点のレビュー」)は、利用者が頼んだときだけ。1 つの agent にまとめて見せる。
- agent は並べて動かさない。

## 自動の確認(ハーネス)

| いつ | 何が | 確かめること |
|---|---|---|
| Go のファイルを編集した直後 | Claude Code の hook(`.claude/hooks/after_edit.py`) | 整形(gofmt、goimports)、golangci-lint、1文字の名前とディレクトリの形(`tools/checks`)。問題があれば Claude に返して直させる |
| Go のファイルを編集した直後(runner の controller) | Claude Code の hook(`.claude/hooks/api_docs_reminder.py`) | `openapi.yaml` と `api.http` がまだ変わっていなければ、直すよう知らせる(止めはしない) |
| Bash を実行する前 | Claude Code の hook(`.claude/hooks/guard_bash.py`) | 検証用でない kubectl、main への commit / merge / push、force push、`--no-verify`、hooks の場所の変更、`.k3s` / `.env` / `.tools` と `git add -f` を断る |
| セッションの開始 | Claude Code の hook(`.claude/hooks/session_start.py`) | ブランチ、道具、git の hooks、承認待ちの仕様書を知らせる |
| 終わろうとしたとき | Claude Code の hook(`.claude/hooks/stop_check.py`) | Go のファイルを変えたのに `task check:changed`(か `task check`)を通していなければ、続けさせる(どちらも `.tools/last-check-ok` を作る) |
| コミットの前 | git の pre-commit(`.githooks/`) | main の上でないこと、`task check:commit`(ステージしたものの秘密の値と、変えた所の lint とテスト) |
| main へのマージと push | git の pre-merge-commit、pre-push | main の上でのマージと、main への push を断る |
| PR | GitHub Actions(`.github/workflows/ci.yml`) | PR は、変えた所に関わるものだけ(`task check:changed` と、関わる E2E)。main に入った後は、`task check` と E2E の全部、コンテナイメージの脆弱性 |

- git の hooks は、clone したら `task hooks:install` で一度だけ有効にする。人がコミットするときも同じ確認を通す。
- 確認を飛ばさない。失敗したら直してからコミットする。`//nolint` で黙らせるときは、理由を書く。

### 変えた所だけを確かめる

`task check:changed` は、main から変わったファイルに関わるモジュールだけの lint とテストを行う。開発中と PR はこれを使う。範囲は `tools/affected.py` が決める。

- 1 つのサービスだけの変更は、そのモジュールだけ。`shared` と `migrate/migration` は、使っているサービスも。
- E2E は、文書と単体テストだけの変更なら流さない。機能の名前のファイル(`route.go`、`volume.go` など)だけの変更なら、その機能のテストと、最小限のテスト(起動、Tenant、Workload、デプロイ)。
- それ以外(土台の `workload` と `tenant`、`shared`、SQL、manifest、Dockerfile など)が 1 つでもあれば、全部。
- main に入った後の CI は、いつも全部を流す。絞ったことで見逃したものは、ここで見つける。落ちたら、次の作業より先に直す。

### task check の中身

lint、テスト、脆弱性の確認は、モジュールごとに並べて動かす(`tools/each_module.sh`。同時に 4 つまで。環境変数 `CHECK_PARALLEL` で変えられる)。lint とテストが終わった後の、hooks のテスト、脆弱性、秘密の値も並べて動かす。

| タスク | 中身 |
|---|---|
| `task lint` | golangci-lint(`.golangci.yml`。層の依存、グローバルな状態、関数の大きさ、エラーの扱い、セキュリティ、ログの書き方など)、`tools/checks`(1文字の名前、ディレクトリの形、コメント、ファイルの行数、層の公開関数、テストの名前、`dbtest` の build タグ、サービスの足し忘れ、Dockerfile の形、列を書くサービス、文書の中のファイルの参照)、hadolint(`task lint:docker`)、redocly(`task lint:openapi`) |
| `task test` | go vet、go test(DB を使うテストを含む)、`model` と `service` のカバレッジ 80% 以上 |
| `task hooks:test` | 品質の仕組みそのもののテスト(危ない操作を断る hook、編集の後の hook、終わるときと開始時の hook、API の文書の hook、git の hooks、`service:new`)。テストケースは `testing.md` の「品質の仕組み」 |
| `task vuln` | govulncheck(Go の依存と Go の版の脆弱性) |
| `task secrets` | gitleaks(コミットの履歴に秘密の値が無いか) |
| `task image:scan` | trivy(コンテナイメージの、修正版のある重大な脆弱性。CI で動かす) |
| `task e2e` | 検証用の k3s での E2E テスト |

## チェック項目

機械で止められない項目を、人(と Claude)の目で見る。

### コミットの前(Claude が自分で確かめる)

- [ ] 仕様書(`dev-docs/specs/`)の、このコミットに関わる受け入れ条件を満たしている。仕様書に無いものを作っていない。
- [ ] `dev-docs/testing.md` と仕様書のテストケースを、テストに書いた。直したバグには、それを再現するテストを足した。
- [ ] コメントは日本語で、なぜそうするかを書いた。
- [ ] DB の列を書くのは、`dev-docs/database.md` の「書く」のサービスだけ。
- [ ] Kubernetes の更新は `update` で、`patch` を使っていない。作るものにラベルを付けた。
- [ ] 秘密の値を、ログ、エラーの文、API の応答に出していない。
- [ ] API を変えたら `openapi.yaml` と `api.http` を直した。
- [ ] サービスを足したら `task service:new` を使い、`compose.yaml`、`compose.k3s.yaml`、`Taskfile.yml`、`architecture.md` に足した。
- [ ] 規則と処理が1つのオブジェクトの中で決まるものは model のメソッドにあり、意味のある値は専用の型にした。依存は `NewXxx()` の引数で渡し、組み立ては `wire.go` だけにある。
- [ ] 行ったテストとレビューの結果を、段階の報告書(`dev-docs/reports/`)に書いた。確かめていないことも書いた(PR の前に)。
- [ ] 決めたことは `dev-docs/memory.md` に、今のコードの形の変化は `dev-docs/architecture.md` に書いた。

### 4 観点のレビュー(利用者が頼んだとき)

観点は次の 4 つ(`.claude/agents/`)。手順はスキル `phase-review`(`.claude/skills/phase-review/`)にある。

| agent | 観点 |
|---|---|
| `review-conventions` | 実装規約(`conventions.md`)と決まり事(`rules.md`)。名前、層、ファイルの分け方、コメント、ログ、エラー |
| `review-design` | 設計(`concepts.md`、`database.md`、`rbac.md`)と仕様書との食い違い。列を書くサービス、状態の決め方、API の形、作る順番 |
| `review-security` | 秘密の値の扱い、認証と権限、SQL、Kubernetes の権限、利用者のコンテナの隔離、入力の検証 |
| `review-tests` | 仕様書と `testing.md` のテストケースの抜け、テストの質(確かめていないテスト、時間に頼るテスト)、E2E の抜け |

- agent は読むだけで、直さない。指摘は「場所、何が違うか、根拠(どの文書のどこ)、重さ」で返す。
- 指摘は全部直すか、直さない理由を PR に書く。直したら `task check:changed` を通し直す(E2E は CI)。

## 重さの決め方

| 重さ | 例 | 扱い |
|---|---|---|
| 必須 | 設計との食い違い、秘密の値の漏れ、データが壊れる、テストの抜け | 直すまで PR を出さない |
| 推奨 | 規約からの小さな外れ、分かりにくいコメント | 直す。直さないなら理由を PR に書く |
| 参考 | 好みの範囲 | 直さなくてよい |

## 文書の書き方

- `CLAUDE.md` と `rules.md` は毎回読まれるので、短く保つ(合わせて 9000 文字まで。`tools/checks` が止める)。足したいときは、長い方の文書に書き、`CLAUDE.md` の表から指す。
- 仕様書と報告書は、仕様が変わる機能のときだけ書く。不具合の直しや、動きの変わらない整理は、PR の本文だけでよい。
- 同じことを 2 か所に書かない。`memory.md` には「何を、なぜ決めたか」だけを 1〜2 行で書き、仕組みの説明は `architecture.md` に置く。

## 決まりを変えるとき

- 決まり(この文書、`conventions.md`、`.golangci.yml`、hooks)を変えるときは、利用者に聞いてから変える。変えた理由を `dev-docs/memory.md` に書く。
- lint が実際のコードに合わないときは、lint の設定を緩める前に、コードを直せないかを考える。
