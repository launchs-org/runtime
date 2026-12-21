# 開発の仕組み: 実装規約の強化(コードの置き方、DI、Docker、書き方)

- 状態: 承認済み(2026-12-21)
- ブランチ: `dev/conventions`(`dev/quality` から切った。PR #1 がマージされたら main に向ける)
- 元の計画: 計画の段階ではなく、品質の仕組み(`dev-docs/review.md`)の続き

## 目的

コードの置き場所、作り方(オブジェクト指向と DI)、Docker、書き方(コメント、命名、大きさ)を決めて、決まりを文書(`dev-docs/conventions.md`)と機械の確認に落とす。段階 1 以降のコードが、最初から同じ形で増えるようにする。

## 決めたこと(2026-12-21、あなたと決めた)

### 作り方(オブジェクト指向と DI)

| 問い | 決めたこと |
|---|---|
| 層 | `controller` / `service` / `repository` / `model`、複数のサービスで使うものは `shared` |
| 層の形 | 構造体とメソッド。依存は `NewXxx()` の引数で受け取り、フィールドに持つ。継承の真似(埋め込みで振る舞いを変える)はせず、部品を組み合わせる。パッケージの公開関数は `New...` だけにし、それ以外は変換や整形などの純粋な補助に限る |
| model と service の分担 | service は手順と、他のものを見ないと決まらない判定を持つ(例: Workload の数が上限か、Volume を別の Workload がマウントしていないか)。model は1つのオブジェクトの中で決まる規則と処理を持つ(値の検証、状態の変更、状態の判断)。フィールドは小文字にして、メソッドで読み書きする |
| 状態の判断 | model のメソッドにする(例: watcher の `Workload.Judge(見えている Pod、今の時刻)`)。時計と Kubernetes の結果を引数で受け取るので、外に依存せず、テストが速い。`testing.md` の「純粋な関数」はこの意味に読み替える |
| 値の型 | 意味のある値は専用の型にする(`Name`、`TenantID`、`WorkloadID`、`ImageRef`、`CPU`、`Memory`、`Quota`、`Port` など)。`New...` で検証し、型があるときは必ず正しい値にする |
| DI の組み立て | 手で組み立てる。`main.go` は起動と停止だけにし、組み立ては各サービスの `wire.go` に移す。DI のライブラリ(wire、fx)は使わない |
| 差し替え(モック) | 手書きの fake。interface は使う側に置き、`New...` は具体型を返す。fake はテストのファイルに置き、呼ばれた順番と受け取った値を記録する。モックのライブラリ(testify の mock、gomock、mockery)は使わない |
| グローバルな状態 | `init()`、パッケージ変数の状態、シングルトン、`time.Now` の直接の呼び出し(時計は外から渡す)を禁止する。許すのは定数と `Err...` の変数だけ |

### 書き方

| 問い | 決めたこと |
|---|---|
| コメント | すべての型、関数、パッケージにコメントを付ける(非公開も含む。テストのファイルは対象外)。名前で始め、日本語で、なぜそうするかを書く。関数の中は、何をしているかを書かず、「なぜそうするか」が自明でない行だけに書く |
| 型の名前 | 役割の接尾辞を付ける(`WorkloadService`、`WorkloadRepository`、`WorkloadController`)。model は付けない(`Workload`、`Tenant`)。コンストラクタは `NewXxx`、エラーは `ErrXxx` |
| interface の名前 | 役割の名前(`WorkloadStore`、`ClusterReader`)。1つのメソッドだけのものは `-er` でもよい(`Authenticator`)。`I...` や `...Interface` は付けない |
| テストの名前 | `Test<型>_<メソッド>`(例: `TestWorkloadService_Scale`)。ケースの名前は日本語(今のとおり) |
| ファイルの名前 | 今のとおり、操作ごとに分ける(`create.go`、`scale.go`、`delete.go`)。決まりは変えない |
| 大きさの上限 | 1ファイル 300 行(テストは 500 行)、1関数 60 行(コメントを除く)、複雑度 15、引数 5 個まで。超えたら分ける |
| shared | 値の型(`Name`、`WorkloadID`、`Port` など)と、全員が同じ意味で使うもの(`Cluster` など)、DB と Kubernetes への接続を `shared` に置く。サービスどうしが互いのコードを import することを禁止する。同じコードのコピーを見つけたら `shared` に移す |
| model の置き場所 | リソース(Tenant、Workload など)の振る舞いは、サービスごとに自分の関心を `model` に持つ。runner は作る規則(検証)、reconciler は manifest の組み立て、watcher は状態の判断。列を書くサービスを分ける決まりと同じ切り方。`shared/model` が大きくならないようにする(2026-12-21 に、全部を `shared/model` に置く案をやめた) |
| DB の行の構造体 | サービスごとに、自分が読み書きする列だけを持つ(GORM の構造体)。他のサービスの列は持たないので、書いてはいけない列を書けない |

### Docker

| 問い | 決めたこと |
|---|---|
| ベースイメージ | タグと digest の両方で固定する(`golang:1.27.5-alpine@sha256:...`、`gcr.io/distroless/static-debian12:nonroot@sha256:...`)。Go の版は `go.mod`、Taskfile、CI と同じ 1.27.5 にそろえる。更新は意図して行う |
| ステージ | build、test、実行用の3つ。test は `go vet` と、DB を使わない単体テストを動かし、通らなければイメージを作らせない |
| 実行の決まり | Dockerfile を lint する(hadolint)。ヘルスチェックを足す(distroless にはシェルが無いので、バイナリに `healthcheck` のサブコマンドを持たせる) |
| Dockerfile の置き方 | 今のとおり、サービスごとに置く。サービス名を除いて、4つが同じ形かを確かめる |

### ハーネス

| 問い | 決めたこと |
|---|---|
| サービスを足すとき | サービスの一覧を1か所(`services.txt`)に置き、compose、compose.k3s、Taskfile、CI、`architecture.md`、`tools/checks` と突き合わせて、足し忘れがあれば失敗にする。ひな形は `task service:new NAME` で作る |
| Claude の hook | 完了前の確認(Stop)、セッション開始時の点検(SessionStart)、API を変えたら文書も直させる |
| 機械の確認 | 列を書くサービスの確認、Kubernetes の `patch` 禁止、openapi と文書の検査 |
| 今のコードへの反映 | PR #1 を先にマージし、規約は `dev/conventions` で別の PR にする |

## 決めたこと(仕様書のレビューで決めた)

| 問い | 決めたこと |
|---|---|
| test ステージで、DB を使わないテストだけを動かす方法 | DB を使うテストのファイルに `//go:build dbtest` を付ける。`task test` は常に `-tags dbtest` を付けて全部動かす。Docker の test ステージは付けずに、単体テストだけ動かす。付け忘れを防ぐため、`tools/checks` が `testdb.Create` を呼ぶテストに build タグが付いているかを確かめる。今の「DB が無ければ失敗にする(飛ばさない)」は、`task test` では変わらない |
| reconciler と watcher の `healthcheck` が確かめるもの | DB に接続できて、クラスタの ID が合っていること。リーダーかどうかは見ない(待機している台も正常) |
| 「すべての型、関数にコメント」の対象 | 生成コードと `_test.go` は対象外。それ以外は、非公開の小さな関数も含める |
| 状態の判断などの model の置き場所 | サービスごとに自分の関心を持つ(上の「model の置き場所」) |

## 作るもの

| 層 | ファイル | 中身 |
|---|---|---|
| ドキュメント | `dev-docs/conventions.md` | 上の「決めたこと」を、規約に書く。`(機械)` の印を付ける |
| ドキュメント | `dev-docs/rules.md`、`testing.md`、`architecture.md`、`review.md` | 決まりの変更に合わせて直す(状態の判断は model のメソッド、interface、DI、Docker、サービスの足し方) |
| ドキュメント | `.claude/agents/review-*.md` | レビューの観点を足す(OO の責務の分け方、値の型、DI、グローバルな状態、コメント) |
| lint | `.golangci.yml` | `gochecknoglobals`、`gochecknoinits`、`funlen`、`gocyclo`、`revive`(引数の数)を足す。`forbidigo` に `time.Now`(時計の実装と main 以外)と k8s の `Patch` を足す。`depguard` にモックのライブラリの禁止と、サービスどうしの import の禁止を足す |
| tools/checks | `names.go` ほか | コメント(すべての型、関数、パッケージ)、ファイルの行数、層のパッケージの公開関数が `New...` だけか、テストの名前、`testdb.Create` を呼ぶテストの build タグ、Dockerfile の同じ形、サービスの一覧と突き合わせ、列を書くサービス(`repository` が書く列を `database.md` と突き合わせる。更新は `Select` か `Update` で列を明示する形に限る)、API を変えたときの文書(`runner/src/controller` を変えたら `openapi.yaml` と `api.http` も変える)、文書の中のファイル名の参照 |
| Docker | 4つの `Dockerfile` | digest で固定、3つのステージ、`HEALTHCHECK`、ラベル。ヘルスチェックは各 `src/main.go` の `healthcheck` サブコマンド |
| Taskfile | `Taskfile.yml` | `lint` に hadolint と openapi の検査を足す。`service:new` を足す |
| Claude の hook | `.claude/hooks/` | `stop_check.py`(Stop)、`session_start.py`(SessionStart)、API の文書の確認(Stop の中に入れる) |
| 今のコードの直し | 各サービス | `wire.go` に組み立てを移す。reconciler と watcher の共通の loop と ClusterRepository を `shared` に移した(`shared/service`、`shared/database`)。型、テスト、コメントを新しい規約に合わせる。`runner/src/model/principal.go` の鍵などを値の型にする |
| CI | `.github/workflows/ci.yml` | 新しい確認は `task check` に入るので、変更は不要(`image:scan` に Docker のビルドの test ステージが入る) |

## 受け入れ条件

- [x] `task check` と `task e2e` が通る(新しい lint、`tools/checks` の確認を含む)
- [x] 4つのサービスの `main.go` が、起動と停止だけになり、組み立ては `wire.go` にある
- [x] reconciler と watcher の重複がなくなっている
- [x] 4つの Dockerfile が digest で固定され、同じ形で、3つのステージを持つ
- [x] `task service:new` で作ったサービスが、足し忘れの確認を通る
- [x] hook のテスト(`task hooks:test`)が新しい hook を含めて通る

## テストケース

「確かめる仕様」は、この仕様書の「決めたこと」の項目。

### tools/checks(単体テスト)

| ケース | 確かめる仕様 |
|---|---|
| コメントの無い型、関数、パッケージ(非公開も)を検出する。`_test.go` と生成コードは見ない | コメント |
| コメントが名前で始まっていなければ検出する | コメント |
| 301 行のファイルを検出する。テストは 500 行まで | 大きさの上限 |
| `service`、`controller`、`repository` のパッケージに `New...` 以外の公開関数があれば検出する(変換用の補助は例外にできる) | 層の形 |
| `Test<型>_<メソッド>` の形でないテストを検出する | テストの名前 |
| `testdb.Create` を呼ぶのに `dbtest` の build タグが無いテストを検出する | 決めること(DB のテスト) |
| 4つの Dockerfile からサービス名を除いて、違いがあれば検出する | Dockerfile の置き方 |
| ベースイメージに digest が無い、Go の版が `go.mod` と違う Dockerfile を検出する | ベースイメージ |
| `services.txt` にあるサービスが、compose、compose.k3s、Taskfile、CI、`architecture.md` のどれかに無ければ検出する | サービスを足すとき |
| `repository` が、`database.md` でそのサービスの列でない列を更新していれば検出する。`Save` や列を明示しない `Updates` も検出する | 機械の確認(列) |
| `runner/src/controller` を変えて、`openapi.yaml` か `api.http` を変えていなければ検出する | API を変えたら文書も |
| 文書の中の、存在しないファイルの参照を検出する | 機械の確認(文書) |

### lint(決まりを破るコードを作って、止まることを確かめる)

| ケース | 確かめる仕様 |
|---|---|
| `init()`、パッケージ変数の状態を置くと失敗する。`Err...` の変数と定数は通る | グローバルな状態 |
| `time.Now` を直接呼ぶと失敗する(時計の実装と `main` は通る) | グローバルな状態 |
| 61 行の関数、複雑度 16、引数 6 個を置くと失敗する | 大きさの上限 |
| モックのライブラリを import すると失敗する | 差し替え |
| 別のサービスのコードを import すると失敗する | shared |
| k8s の `Patch` を呼ぶと失敗する | 機械の確認(patch) |

### hooks(`task hooks:test`)

| ケース | 確かめる仕様 |
|---|---|
| Stop の hook: Go のファイルが変わっていて `task check` が通らなければ、続けさせる(終了コード 2)。変わっていなければ何もしない。続けさせた後にもう一度止まったときは、無限に続けず通す(`stop_hook_active`) | 完了前の確認 |
| SessionStart の hook: 道具と git の hooks が入っていなければ知らせる。今のブランチと、仕様書の状態を表示する | セッション開始時の点検 |
| 仕様書の状態が「承認済み」でないブランチで、サービスの `src/` を変えていたら、Stop の hook が指摘する | 仕様書の流れ(`review.md` の2) |

### 今のコードの直し(既存のテストが通ること)

| ケース | 確かめる仕様 |
|---|---|
| `task check` と `task e2e` が、直した後も通る | 受け入れ条件 |
| reconciler と watcher の `loop` のテストが、`shared` に移った後も同じケースで通る | shared |
| Docker の test ステージが、DB を使わない単体テストだけを動かして通る。DB を使うテストは `task test` で動く | 決めること(DB のテスト) |
| `healthcheck` が、DB と ID が合うときに 0、合わないときに 1 を返す | ヘルスチェック |
| `task service:new sample` で作った一式が、`tools/checks` を通り、`task lint` と `task test` が通る(確認の後に消す) | サービスを足すとき |

## やらないこと

- 段階 1 以降(Tenant など)のコード。規約に沿った形で、段階 1 で作る。
- モックのライブラリ、DI のライブラリ。
- 監視(OTel)と Kubernetes のバージョンの確認(別の PR)。

## リスクと注意

- 新しい lint と確認が、今のコードに多くの指摘を出す。直しは今のコードの形を大きく変えるので、`dev/conventions` を小さく分けてコミットする。
- 「すべてにコメント」は、書く量が増える。名前の繰り返しにならないよう、なぜを書く(`review-conventions` が見る)。
- `testdb.Create` を使うテストに build タグを付けるので、タグ無しで `go test` を直接動かすと DB のテストが動かない。`task test` は常にタグを付ける。タグを付け忘れたファイルは `tools/checks` が止める。
- digest の固定は、意図した更新のときに手で直す。更新のたびに digest も調べる手間が増える。

## 実装での変更と、まだ無いもの(2026-12-21)

仕様書のとおりには作らなかったもの。次の段階の前に、必要なら足す。

| 仕様書 | 実装 | 理由 |
|---|---|---|
| API を変えたときの文書の確認を `tools/checks` で止める | Claude の hook(`api_docs_reminder.py`)で知らせるだけ。`openapi.yaml` の書き方は `task lint:openapi` | `tools/checks` は差分を見ない作りで、止めるには比べる元のブランチを知る必要がある。controller の直しがすべて API の変更とは限らないので、止めずに知らせる |
| Stop の hook が、承認済みでない仕様書のブランチで `src/` を変えていたら指摘する | 未実装(`session_start.py` が承認待ちの仕様書を知らせるところまで) | 仕様書とブランチの対応を決める決まりがまだ無い |
| Stop の hook が終了コード 2 で続けさせる | JSON の `decision: block` で続けさせる | Claude Code の hook の正式な返し方に合わせた |
| lint の「決まりを破るコードを作って止まることを確かめる」テスト | 未実装(lint の設定は、既存のコードで通ることだけ確かめた) | 設定の追加時に、実際のコードの指摘を直して確かめた。専用のテストは後で足す |
| `task service:new` で作った一式に `task lint` と `task test` を通す | `tools/checks` の足し忘れの確認だけ通す(`tools/test_service_new.py`) | 骨組みは watcher の写しで、`TODO` の説明を書く前提。lint とテストまでは通していない |
| Dockerfile の `ラベル` | 付けていない | 使う場面が無い |
| `healthcheck` が DB と ID が合うときに 0、合わないときに 1 を返すテスト | runner は単体テストあり。reconciler と watcher は `wire` を通る処理なので、E2E と compose の実行で確かめる(単体テストは無い) | `wire` が DB と Kubernetes に実際につなぐため |
| `Principal` などの値の型 | `PaaSKey` は元から値の型。空の鍵の判定を `PaaSKey.Matches` に、呼び出し元の作り方を `NewPaaSPrincipal` に移した | 鍵の文字列(`token`)を専用の型にするのは、Workload の鍵を足す段階 8 で一緒に行う |
