# 段階 9: 状態の合わせ方の残り の報告書

- 仕様書: `dev-docs/specs/09-reconcile-rest.md`
- 日付: 2026-12-23

## まとめ

9a(DB に無いものと古い版の片付け)、9b(作り方の移行)、9c(watch で受け取る)を作り、単体、DB、E2E で確かめた。

## 自動の確認

| 確認 | 結果 | どのコミットで |
|---|---|---|
| `task check` | 通った | 9a: main を取り込む前(03b67d3)。取り込んだ後は、コミットの前の確認 |
| CI | 通った(1 回) | 9a: ac26942(PR #29) |
| `task check` | 通った | 9b: main を取り込む前(448156f)。取り込んだ後は、コミットの前の確認 |
| `task e2e` | 通った(374 秒、1 回) | 9c: 7415821。9a と 9b のレビューの直しは、まだ入っていない |
| `task e2e` | 通った(419 秒、1 回) | 9a と 9b を合わせたもの(448156f)。main を取り込む前 |

## 受け入れ条件と、確かめたテスト

| 受け入れ条件 | テスト |
|---|---|
| 行の無いものは消え、印の無いものは残る | `TestCleanup_Orphans`(E2E)、`TestCleanupStep_Orphans`、`TestClient_ListManaged` |
| 残す版と消す版 | `TestCleanupRepository_OldVersions`(DB)、`TestCleanupStep_OldVersions` |
| 上限を超えると古い版が消え、今の版は動き続ける | `TestCleanup_OldVersions`(E2E) |
| 止めている間に変わったものに、再開した後で追いつく | `TestDowntime_CatchesUp`(E2E) |
| ハッシュの違う Workload だけが、移行で置き換わる | `TestDowntime_ManifestMigration`(E2E)、`TestClient_Outdated` |
| 移行の失敗が `degraded` になり、残りが続く。同時の数を超えない | `reconciler/src/workload/service/manifest_migration_test.go`、`reconciler/src/workload/repository/manifest_migration_test.go`(DB) |
| 移行は、古い reconciler が動いていれば始めない | `shared/database/leader_once_test.go`(DB) |
| 写しが最新なら API を読まない。無いか、できる前なら API を読む | `TestCache_Get`、`TestCache_List`、`TestCache_NotStarted` |
| 写しを読んだ判断のままでは、何も書かない | `TestCache_RefusesWrites`(Kubernetes)、`TestWorkloadStep_StaleCache`(DB) |
| 2 つの reconciler の更新は、片方が Conflict | `TestClient_TwoLeaders` |

## レビューの指摘と対応

| 誰が | 重さ | 指摘 | 対応 |
|---|---|---|---|
| /code-review(medium、9a) | 必須 | 片付けられないものが 20 件たまると、後ろの片付けが止まる | 続きの位置を回をまたいで持ち、失敗しても後ろへ進む(`TestCleanupStep_Pages`、`TestCleanupRepository_Pages`) |
| 同上 | 必須 | リーダーが重なると、巻き戻した直後の版の ConfigMap と Secret を消すことがある | 消す直前に DB で確かめ直し、間を短くした。完全には防げないが、起きても次の回に作り直される(`TestCleanupStep_Reused`) |
| /code-review(low、9b) | 必須 | 途中で止めた移行をやり直すと、入れ替え中のものを待たずに次を置き換え、同時の数を超える | 入れ替えが一度も終わっていないものも対象にして、終わるまで待つ(`TestClient_Outdated`) |
| 同上 | 必須 | 期限に下限(30 秒)を当てていないので、短い期限の古い版が、正常でも失敗になる | watcher と同じ下限を使う(`TestManifestMigration_ShortTimeout`) |
| /code-review(low、9c) | - | 指摘なし | - |
| CI(#31 と、9b をマージした main) | 必須 | E2E が `go test` の既定の上限(10 分)で打ち切られた。CI での時間は、テストが増えるたびに 505 秒から 594 秒まで伸びていた | 上限を 25 分にした |

## 確かめていないこと

- watch にしたことで、API サーバーへの読み取りがどれだけ減ったか(測っていない)。
- 数千の Workload がある環境での、片付けの時間。
- 空の DB や古いバックアップにつないだときの動き(仕様では、行の無いものが Volume も含めて消える)。
