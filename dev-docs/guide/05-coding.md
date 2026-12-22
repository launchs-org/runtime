# 5. コーディング規約と命名規則

最終更新: 2026-12-22 18:48 JST

[← アーキテクチャ](04-architecture.md) | [目次](README.md) | [次: 変更の作り方 →](06-recipes.md)

よく使うものをまとめた。全部の決まりは [conventions.md](../conventions.md) にある。**(機械)** は lint か `tools/checks` が止める。

- [最初に覚える 8 つ](#最初に覚える-8-つ)
- [命名規則](#命名規則)
- [型と関数の形](#型と関数の形)
- [コメント](#コメント)
- [エラー](#エラー)
- [ログ](#ログ)
- [DB と Kubernetes](#db-と-kubernetes)
- [大きさの上限](#大きさの上限)
- [規則に合わないとき](#規則に合わないとき)

## 最初に覚える 8 つ

1. 1 文字の名前は使わない。`i` も `t` も `w` も禁止(機械)。
2. すべての型と関数に、日本語のコメントを付ける(機械)。
3. 依存は `NewXxx()` の引数で受け取り、組み立ては `wire.go` だけで行う。
4. グローバルな変数と `init()` は使わない(機械)。
5. `time.Now()` を直接呼ばず、時計を引数で受け取る(機械)。
6. 環境変数は `config` だけで読む。
7. 秘密の値を、ログ、エラーの文、API の応答に出さない。
8. サービスどうしは import しない。共有するものは `shared/` に置く(機械)。

## 命名規則

### 決まった名前

| もの | 名前 |
|---|---|
| テストの引数 | `test`(`t` ではない) |
| 表で回すテスト | `cases` と `testCase` |
| HTTP の引数 | `writer` と `request` |
| レシーバー: controller / service / repository | `ctrl` / `svc` / `repo` |
| レシーバー: model など | 型の名前を小文字に(`workload`、`leader`) |
| レシーバー: テストの偽物 | `fake` |
| context | `ctx`(リーダーの間だけ有効なものは `leaderCtx`) |
| ループの添字 | `index`(`i` ではない) |

### 型、関数、ファイル

| もの | 決まり | 例 |
|---|---|---|
| 層の型 | 役割を後ろに付ける | `WorkloadService`、`WorkloadRepository`、`WorkloadController` |
| model の型 | 付けない | `Workload`、`Tenant` |
| コンストラクタ | `New` + 型 | `NewWorkloadService` |
| 規則違反のエラー | `Err` で始める | `ErrInvalidImage` |
| interface | 役割の名前。`I` や `Interface` は付けない | `WorkloadStore`、`ClusterReader` |
| テスト(機械) | `Test<型>_<メソッドか場面>` | `TestWorkloadService_Scale` |
| テストのケース名 | 日本語で、確かめること | `"name が 64 文字なら 400"` |
| ファイル | 操作ごと | `deploy.go`、`rollback.go` |
| ブランチ | `サービス名/機能名` か `dev/機能名` | `watcher/judge`、`dev/quality` |
| API の JSON と DB の列、ログの key | `snake_case` | `spec_version` |
| 数の項目 | 単位を名前に入れる | `memory_mib`、`stop_grace_seconds` |
| 環境変数 | 大文字の `SNAKE_CASE` | `RECONCILE_INTERVAL` |

- 略さない(`cfg` と `ctx`、上の表のレシーバーは例外)。
- 実行基盤の用語(Tenant、Workload、Instance)を使う。Deployment や Pod という言葉は `cluster` の中だけ。

## 型と関数の形

意味のある値は専用の型にし、検証を通った値だけが作れるようにする。

```go
// Name は、Workload の名前。NewName を通った値だけが存在する。
type Name struct{ value string }

// NewName は、名前の決まりを確かめて Name を作る。
func NewName(value string) (Name, error) { /* 長さと形を確かめる */ }
```

service は、使う側で interface を宣言し、必要なメソッドだけを持たせる。`New...` は具体の型を返す。

```go
// WorkloadStore は、WorkloadService が使う保存先。
type WorkloadStore interface {
	Get(ctx context.Context, id model.WorkloadID) (model.Workload, error)
}

// NewWorkloadService は WorkloadService を作る。
func NewWorkloadService(store WorkloadStore, now func() time.Time) *WorkloadService {
	return &WorkloadService{store: store, now: now}
}
```

## コメント

- 名前から始める(機械)。何をするかに加えて、**なぜそうするか**を書く。
- 最初の文が[コードの索引](code/README.md)に載るので、1 文で役割が分かるようにする。
- 関数の中は、読んで分からない「なぜ」にだけ付ける。

```go
// Deploy は、Workload の中身を新しい Spec に差し替える(デプロイ)。
// レジストリへの問い合わせは遅いので、トランザクションの外で行う(行ロックを持ったまま待たないため)。
```

## エラー

```go
if err := svc.store.Save(ctx, workload); err != nil {
	return fmt.Errorf("Workload の保存: %w", err) // 何をしていたかを、日本語で前に付ける
}
if errors.Is(err, model.ErrNotFound) { /* == で比べない(機械) */ }
```

API の `code` に変えるのは controller だけ。捨てるエラーは `_ =` と書き、理由をコメントに残す。

## ログ

```go
slog.InfoContext(ctx, "Workload の状態を更新します", "workload_id", workload.ID.String(), "status", state.Status)
```

メッセージは決まった日本語にし、変わる値は key と value で渡す(機械)。`fmt.Println` は使えない(機械)。Spec や env を丸ごと渡さない。

## DB と Kubernetes

- DB は GORM。`AutoMigrate` と `Save` は使わない(機械)。値は必ず引数(`?`)で渡す(機械)。
- 確認と書き込みは、1 つのトランザクションの中で行う。
- Kubernetes のものには、必ず `app.kubernetes.io/managed-by=runner` と `launchs.org/...` のラベルを付ける。
- `patch` は使わない(機械)。

## 大きさの上限

| もの | 上限(機械) |
|---|---|
| ファイル | 300 行(テストは 500 行) |
| 関数 | 60 行 |
| 引数 | 5 個 |
| 循環的複雑度 | 15 |

## 規則に合わないとき

- まずコードを直せないかを考える。どうしても要るときだけ、`//nolint:名前 // 理由` を書く。理由が無いと lint が断る。
- 規則そのものを変えたいときは、先に相談し、決めた理由を [memory.md](../memory.md) に書く。
