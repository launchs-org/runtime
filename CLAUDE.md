# launchs

Kubernetes 上でコンテナを簡単に実行するシステム。

@dev-docs/rules.md

## 文書は、要る所だけ読む

毎回読むのは、このファイルと `rules.md` だけ。ほかは、下の表から当てはまるものを選び、`grep -n '^##'` で見出しを見て、要る節だけを読む(どれも長いので、丸ごと読まない)。

| 知りたいこと、すること | 読む所 |
|---|---|
| 用語、Tenant や Workload などの仕様、状態の意味 | `dev-docs/concepts.md` の、その名前の節 |
| 今のコードの形、機能ごとの仕組みと、そうした理由 | `dev-docs/architecture.md` の、その機能の節 |
| テーブルの列、どの列をどのサービスが書くか、ロックの順番 | `dev-docs/database.md` の、そのテーブルの節 |
| Kubernetes の権限 | `dev-docs/rbac.md` の、そのサービスの節 |
| 名前、エラー、ログ、テストなどの書き方 | `dev-docs/conventions.md` の、その節(多くは lint が止める) |
| 仕様書、レビュー、PR、マージの進め方 | `dev-docs/review.md` |
| なぜそう決めたか(過去の判断) | `dev-docs/memory.md` を grep する |
| テストの方針とケース | `dev-docs/testing.md` |
| 運用、更新の手順、環境変数 | `dev-docs/operations.md`、`dev-docs/guide/09-environments.md` |
| 関数がどこにあるか | コードを grep する(一覧は `dev-docs/guide/code/`) |
| 段階ごとの仕様 | `dev-docs/specs/` |

仕様や決まりを変えるとき、下の「間違えると危ないこと」に関わるときは、推測せずに、当てはまる節を必ず読む。

## 全体の形

| サービス | 向き | 仕事 |
|---|---|---|
| runner | API → DB | あるべき状態を受け取って書く。Kubernetes は読むだけ |
| reconciler | DB → Kubernetes | 作る、変える、消す |
| watcher | Kubernetes → DB | 状態の書き戻し。Kubernetes は読むだけ |
| logger | Fluent Bit → DB | ログの保存と片付け。Kubernetes は使わない |
| migrate | | マイグレーションと、DB とクラスタの組み合わせの記録。最初に 1 回だけ |

- 依存の向きは `controller` → `service` → `repository`(DB)と `cluster`(Kubernetes)。間は、使う側に置いた interface で結ぶ。`model` は、どの層からも使う。
- サービスどうしは import しない。共通のものは `shared/`。
- DB の内容が常に正。

## 間違えると危ないこと

- DB の 1 つの列を書くサービスは 1 つだけ。受け付け(`delete_requested_at`、`generation`、台数など)は runner、状態(`status`、`observed_*` など)は watcher。
- ロックの順番は Tenant → Volume → Route → Workload。
- 秘密の値(`secret: true` の env と files、鍵、接続文字列)を、ログ、エラーの文、API の応答、トレースに出さない。
- Workload の鍵で使える API は、対応表に権限と一緒に登録したものだけ。
- Kubernetes の更新は resourceVersion 付きの `update` だけ(`patch` は使わない)。作るものには印のラベルを付け、印の無いものと、持ち主の違うものには触らない。
- watcher と reconciler の手元の写しは「何もしなくてよい」の判断だけに使う。書く前には必ず API を読み直す(DB に書く所は `RequireLive`)。
- 権限の表(`rbac.md`)を変えたら、`deploy/base/system/rbac.yaml` と E2E の `TestRBAC_ExactlyTheTable` も変える。
- kubectl は検証用の k3s(`task k3s:kubectl -- ...`)か、検証用の Talos(`--context admin@home-cluster` を毎回名指し)だけ。

## よく使うコマンド

```sh
task check:changed # 変えた所だけの lint とテスト(開発中と PR の前はこれ)
task check         # 全部(main に入った後に CI が流す)
task fmt           # 整形
task docs:code     # 関数の一覧を作り直す
task up / down     # PostgreSQL と実行基盤を Docker で起動、停止
task k3s:up / down # 検証用クラスタ(動作確認)
task e2e           # E2E(時間がかかるので、普段は CI に任せる)
task talos:up      # 検証用の Talos に入れる
task service:new -- 名前  # 新しいサービスの骨組みと登録
```

出力の長いコマンドは、ファイルに書いて、要る行だけを読む(読んだものは、その後の操作のたびに読み直されるため)。
