# 実装規約

最終更新: 2026-12-23 18:19 JST

コードの書き方の決まり。`dev-docs/rules.md` の決まり事を、コードの形まで具体にしたもの。
`(機械)` と付けたものは、lint(`.golangci.yml`)か `tools/checks` が止めるので、破ると編集の直後とコミットの前に失敗する。それ以外はレビュー(`dev-docs/review.md`)で見る。

## 名前

- 1文字の名前は使わない。変数、引数、戻り値、レシーバー、型引数、range の変数、構造体のフィールド、テストの引数も同じ(機械: `tools/checks`)。
- 決まった名前:

| もの | 名前 |
|---|---|
| テストの引数(`*testing.T`) | `test` |
| 表で回すテストの一覧と1件 | `cases` と `testCase` |
| `http.ResponseWriter` と `*http.Request` | `writer` と `request` |
| service、controller、repository のレシーバー | `svc`、`ctrl`、`repo` |
| model と、その他の型のレシーバー | 型の名前を小文字にしたもの(`principal`、`key`、`cluster`、`loop`、`leader`、`client`) |
| テストの偽物のレシーバー | `fake` |
| context | `ctx`(リーダーの間だけ有効なものは `leaderCtx`) |

- 型の名前は、実行基盤の用語(`dev-docs/concepts.md`)を使う。Kubernetes の言葉(Deployment、Pod など)は `cluster` 層の中だけで使う。
- 略さない(`cfg` と `ctx`、上の表のレシーバーは例外)。
- 型には役割の接尾辞を付ける: `WorkloadService`、`WorkloadRepository`、`WorkloadController`。model には付けない(`Workload`、`Tenant`)。コンストラクタは `NewXxx`、決まりを破ったときのエラーは `ErrXxx`。
- interface は役割の名前にする(`WorkloadStore`、`ClusterReader`)。メソッドが1つなら `-er` でもよい。`I...` や `...Interface` は付けない。
- テストの名前は `Test<型>_<メソッドか場面>`(例: `TestWorkloadService_Scale`)。ケースの名前は日本語で、確かめることを書く(機械: `tools/checks`)。

## 層とファイル

- 機能ごとに分けたパッケージ(`src/<機能>/<層>`)は、`base` と自分の `model` だけを使う(機械: `tools/checks`)。
- 層の依存の向き(機械: depguard)。
  - `model` は他の層と、GORM、Kubernetes、`net/http`、`database/sql` を使わない。
  - `service` は `model` だけを使い、DB と Kubernetes は interface で受け取る。
  - `controller` は `service` を interface で受け取る。DB と Kubernetes を直接使わない(`/healthz` も interface を通す)。
  - `repository` は DB だけ、`cluster` は Kubernetes だけを扱う。
- interface は使う側(`service`、`controller`)に置く。必要なメソッドだけを持たせる。`New...` は interface ではなく、具体の型を返す。
- 層は、構造体とメソッドで書く。依存は `NewXxx()` の引数で受け取り、フィールドに持つ。型を埋め込んで継承のように使わない。
  - controller、service、repository、cluster のパッケージが公開する関数は `New...` だけ(機械: `tools/checks`)。
- 手順と判断の分け方:
  - `service` は手順を組み立てる。他のデータを見ないと決まらない判定(Workload の数の上限、Volume が他の Workload にマウントされているか)も `service` が行う。
  - `model` は、1つのオブジェクトの中で決まる規則と処理を持つ(検証、状態の変更、状態の判断。例: `Workload.Judge(pods, now)`)。
- 意味のある値は専用の型にする(`Name`、`WorkloadID`、`ImageRef`、`CPU`、`Memory`、`Quota`、`Port` など)。`string` や `int` のまま持ち回らない。
- model の置き場所は、サービスごとに自分の関心を持つ(runner は作る規則と検証、reconciler は manifest の組み立て、watcher は状態の判断)。`shared/model` には、値の型と、全員が同じ意味で使うもの(`Cluster` など)だけを置く。DB の行の構造体もサービスごとに持ち、自分が書く列だけを入れる。
- 2つ以上のサービスで使うものは `shared/` に置く。サービスどうしの import は禁止(機械: depguard)。
- 組み立て(DI)は手で書く。`main.go` は起動と停止だけで、部品を作ってつなぐ処理は各サービスの `wire.go` に置く。DI のライブラリは使わない。
- モックは、そのテストのファイルに、手書きの fake を置く。モックのライブラリは使わない(機械: depguard)。
- 次は禁止(機械: gochecknoglobals、gochecknoinits、forbidigo)。例外は定数と `Err...` の変数だけ。
  - `init()`、グローバルな状態、シングルトン。
  - `time.Now` の直接呼び出し(時計を `func() time.Time` で外から受け取る。`main.go` とテストは除く)。
- ファイルは操作ごとに分ける(`create.go`、`scale.go`、`delete.go`)。1つのファイルに、関係の無い操作を混ぜない。
- 複数のサービスで使うものは `shared/` に置き、サービスごとに写さない。
- `internal/` は作らない(機械: `tools/checks`)。

## model

- 値の決まり(長さ、範囲、形)は、`New...` のコンストラクタで確かめる。検証を通った値だけが、model の型として存在するようにする。
- 外から変えられたくないフィールドは小文字にし、メソッドで読ませる。
- 決まりを破ったときのエラーは `Err...` の変数にし、service と controller は `errors.Is` で見分ける。API のエラーの `code` への対応は controller だけが持つ。

## エラー

- 包むときは `fmt.Errorf("何をしていたか: %w", err)` で、何をしていたかを日本語で前に付ける(機械: errorlint)。
- 比べるときは `errors.Is` と `errors.As` を使う(機械: errorlint)。
- エラーの文に、秘密の値(鍵、秘密の env と files、接続文字列のパスワード)を入れない。エラーの文は、ログだけでなく、トレースの区間にも付き、OTLP で外の送り先にも届く。
- 捨てるエラーは `_ =` と書き、捨ててよい理由をコメントに書く(機械: errcheck)。

## ログ

- `log/slog` を使う。`fmt.Print...` と `log` は使わない(機械: forbidigo)。
- メッセージは日本語の決まった文にし、変わる値は key と value で渡す(機械: sloglint。key は snake_case)。

```go
slog.Info("リーダーになりました", "service", leader.name)
```

- 秘密の値はログに出さない。Spec や env を丸ごとログに渡さない。
- context が使える場所では、context を持つ呼び出し(`slog.InfoContext`)にする。トレースの ID(`trace_id`)がログに付く(機械: sloglint の `context: scope`)。`main` の起動の前など context が無い場所は、`slog.Info` のままでよい。

## context と時間

- DB、Kubernetes、HTTP の呼び出しには必ず context を渡す(機械: noctx、contextcheck)。
- 待つときは `time.Sleep` を使わず、context で止められる `time.NewTimer` や `select` を使う(機械: forbidigo。テストは例外)。
- 今の時刻が判断に関わる処理は、時計を外から渡す(テストで時刻を決められるようにするため)。

## 設定

- 環境変数は各サービスの `config` だけで読む。他の層は `os.Getenv` を使わない。
- 秘密の値(鍵、接続文字列)に既定値を持たせない。無ければ起動を止める。
- 値の中身の決まり(鍵の長さなど)は `config` ではなく model で確かめる。

## DB(repository)

- GORM を使う。`AutoMigrate` は使わない(機械: forbidigo)。テーブルの変更は `migrate/migration/` の番号付きの SQL で行う。
- SQL の文字列に値を埋め込まない。値は必ず引数(`?` か `$1`)で渡す(機械: gosec)。
- 書いてよい列は `dev-docs/database.md` の「書く」の列のサービスだけ。行の構造体(`TableName()` を持つ型)は、自分が書く列だけを持つ(機械: `tools/checks`)。GORM の `Save` は使わない(機械: forbidigo)。
- 確認と書き込みは1つのトランザクションで行い、ロックの順番は Tenant → Volume → Route → Workload にする(`dev-docs/database.md`)。

## Kubernetes(cluster)

- 更新は `update`(resourceVersion 付き)で行い、`patch` は使わない(`dev-docs/rbac.md`)(機械: forbidigo)。
- 作るものには必ず `app.kubernetes.io/managed-by=runner` と `launchs.org/...` のラベルを付ける(`dev-docs/database.md` のラベル)。

## コメント

- 日本語で書く。何をするかに加えて、なぜそうするかを書く。
- すべての型、関数、パッケージにコメントを付ける。非公開のものも同じ。生成コードと `_test.go` は対象外(機械: `tools/checks`)。
- コメントは名前から始める(`// Foo は...`)(機械: `tools/checks`)。
- 関数の中のコメントは、「なぜ」が読み取れない行にだけ付ける。何をしているかが読めばわかる行には付けない。
- 決まりを外すとき(`//nolint` や `_ =`)は、理由を必ず書く(機械: nolintlint)。

## 大きさ

- ファイルは 300 行まで(テストは 500 行)(機械: `tools/checks`)。
- 関数は 60 行まで(コメントを除く)、循環的複雑度は 15 まで、引数は 5 個まで(機械: funlen、gocyclo、revive)。超えそうなら分ける。

## Docker

- ベースイメージはタグと `@sha256:` の両方で固定する。Go のイメージの版は `go.mod`、Taskfile、CI と同じにする(機械: `tools/checks`)。
- ステージは3つ: build、test(`go vet` と、DB を使わない単体テスト)、実行用(distroless の nonroot)(機械: `tools/checks`)。
- サービス名を除いて、4つの Dockerfile は同じ形にする(機械: `tools/checks`)。hadolint で確かめる(`task lint:docker`)。
- `HEALTHCHECK` を付ける。distroless にはシェルが無いので、バイナリの `healthcheck` サブコマンドを使う(reconciler と watcher は、DB に接続でき、クラスタの ID が合うこと。リーダーかどうかは見ない)。

## サービスを足す

- `services.txt` に足す。`task service:new -- 名前` が、骨組みと登録(compose、compose.k3s、Taskfile、`architecture.md`)を行う。
- 足し忘れは `tools/checks` が `services.txt` と突き合わせて止める(機械)。

## テスト

- 表で回すテストにする(`cases` と `testCase`、`test.Run(testCase.name, ...)`)。名前は日本語で、確かめることを書く。
- 偽物は、そのテストのファイルに置き、呼ばれた順番や受け取った値を記録できるようにする。
- DB を使うテストは本物の PostgreSQL で動かし、`testdb.Create(test)` で使い捨てのデータベースを作る。接続先が無ければ失敗にする(飛ばさない)。
  - DB を使うテストのファイルには `//go:build dbtest` を付ける(機械: `tools/checks`)。`task test` は常に `-tags dbtest` で全部動かし、Docker の test ステージは付けずに単体テストだけ動かす。
- 補助関数の先頭で `test.Helper()` を呼ぶ(機械: thelper)。
- context は `test.Context()` を使う(機械: usetesting)。
- `model` と `service` のカバレッジは 80% 以上(機械: `task test`)。
- どのテストを書くかは `dev-docs/testing.md` と、段階の仕様書(`dev-docs/specs/`)にある。

## API

- API を足したり変えたりしたら、`runner/docs/openapi.yaml` と `runner/docs/api.http` も直す。controller を直したときは、Claude の hook が、まだ変わっていない文書を知らせる。`openapi.yaml` の書き方は `task lint:openapi` で確かめる(機械)。
- 文書の中の、ファイルの経路(`dev-docs/...` など)は実在するものだけを書く(機械: `tools/checks`)。
- エラーは `{error: {code, message, details}}`。`code` は openapi.yaml の一覧にあるものだけを使う。
