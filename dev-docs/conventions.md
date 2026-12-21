# 実装規約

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

## 層とファイル

- 層の依存の向き(機械: depguard)。
  - `model` は他の層と、GORM、Kubernetes、`net/http`、`database/sql` を使わない。
  - `service` は `model` だけを使い、DB と Kubernetes は interface で受け取る。
  - `controller` は `service` を interface で受け取る。DB と Kubernetes を直接使わない(`/healthz` も interface を通す)。
  - `repository` は DB だけ、`cluster` は Kubernetes だけを扱う。
- interface は使う側(`service`、`controller`)に置く。必要なメソッドだけを持たせる。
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
- エラーの文に、秘密の値(鍵、秘密の env と files、接続文字列のパスワード)を入れない。
- 捨てるエラーは `_ =` と書き、捨ててよい理由をコメントに書く(機械: errcheck)。

## ログ

- `log/slog` を使う。`fmt.Print...` と `log` は使わない(機械: forbidigo)。
- メッセージは日本語の決まった文にし、変わる値は key と value で渡す(機械: sloglint。key は snake_case)。

```go
slog.Info("リーダーになりました", "service", leader.name)
```

- 秘密の値はログに出さない。Spec や env を丸ごとログに渡さない。
- 段階 0 の監視の追加(OpenTelemetry)の後は、context を渡して、トレースの ID が付くようにする(`slog.InfoContext`)。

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
- 書いてよい列は `dev-docs/database.md` の「書く」の列のサービスだけ。
- 確認と書き込みは1つのトランザクションで行い、ロックの順番は Tenant → Volume → Workload にする(`dev-docs/database.md`)。

## Kubernetes(cluster)

- 更新は `update`(resourceVersion 付き)で行い、`patch` は使わない(`dev-docs/rbac.md`)。
- 作るものには必ず `app.kubernetes.io/managed-by=runner` と `launchs.org/...` のラベルを付ける(`dev-docs/database.md` のラベル)。

## コメント

- 日本語で書く。何をするかに加えて、なぜそうするかを書く。
- 公開する型と関数には、名前から始まるコメントを付ける。
- 決まりを外すとき(`//nolint` や `_ =`)は、理由を必ず書く(機械: nolintlint)。

## テスト

- 表で回すテストにする(`cases` と `testCase`、`test.Run(testCase.name, ...)`)。名前は日本語で、確かめることを書く。
- 偽物は、そのテストのファイルに置き、呼ばれた順番や受け取った値を記録できるようにする。
- DB を使うテストは本物の PostgreSQL で動かし、`testdb.Create(test)` で使い捨てのデータベースを作る。接続先が無ければ失敗にする(飛ばさない)。
- 補助関数の先頭で `test.Helper()` を呼ぶ(機械: thelper)。
- context は `test.Context()` を使う(機械: usetesting)。
- `model` と `service` のカバレッジは 80% 以上(機械: `task test`)。
- どのテストを書くかは `dev-docs/testing.md` と、段階の仕様書(`dev-docs/specs/`)にある。

## API

- API を足したり変えたりしたら、`runner/docs/openapi.yaml` と `runner/docs/api.http` も直す。
- エラーは `{error: {code, message, details}}`。`code` は openapi.yaml の一覧にあるものだけを使う。
