# 段階 11: 履歴 の報告書

- 仕様書: `dev-docs/specs/11-history.md`
- 日付: 2026-12-23

## まとめ

状態の履歴と、終わった Instance の記録を足した。あわせて、watcher が、変わったものをキューに積んで、間隔を待たずに 1 つずつ見直すようにした。

## 自動の確認

| 確認 | 結果 | どこで |
|---|---|---|
| `task check` | 通った | 手元 |
| `task e2e` | 通った(手元では流していない) | CI |

## 受け入れ条件と、確かめるテスト

| 受け入れ条件 | テスト |
|---|---|
| 1 台消えて直るまでと、消えた Instance の終わり方とログ | `TestHistory_InstanceGone`(E2E) |
| 落ちるたびに終了コードが残る | `TestHistory_Crash`(E2E) |
| job の終わりが残る | `TestHistory_Job`(E2E) |
| 状態と履歴は、両方書かれるか、どちらも書かれない | `TestWorkloadRepository_UpdateStateEvent`(DB) |
| 古いものと、件数を超えたものだけが消える | `TestHistoryRepository_Prune`(DB) |
| 変わった 1 つだけを、間隔を待たずに見直す。止めて始め直すと全部を見直す | `TestLoop_Watch`、`TestQueue_Take`、`TestClient_NotifyChanges`、`TestStep_RunFor`(単体) |
| リーダーの watcher が落ちても、その間に消えた Instance が 1 件だけ残る | `TestDowntime_WatcherKilled`(E2E)、`TestHistoryRepository_RecordExit`(DB) |
| 基盤の都合で消されたものは `evicted` になる | `TestExitCollector_Reason`(単体) |

## 検証用の Talos で確かめたこと

| したこと | 結果 |
|---|---|
| web の Instance を 1 つ消すのとほぼ同時に、watcher を 1 台強制で落とす(リーダーだったかは見ていない) | 2 台 → 1 台 → 2 台(13 秒)と、`stopped` が残った |
| ノードを受け入れ停止にして、Volume 付きの Redis を Eviction API(drain と同じ操作)で追い出す | 別のノードに移り、約 24 秒で戻った。Volume の元のファイルを読み込んで起動し、終わりは `evicted` で残った |

## レビューの指摘と対応

| 誰が | 重さ | 指摘 | 対応 |
|---|---|---|---|
| /code-review(low) | 必須 | リーダーが重なると、理由や版だけの変化が 2 行残る | 直前の 1 件と同じ中身なら足さない |
| 同上 | 必須 | 前に再起動した Instance がノードごと消えると、終わりが残らない | 今のコンテナの終わりが記録されているかで判断する |

## 確かめていないこと

- `kubectl drain` そのもの。同じ操作(受け入れ停止と Eviction API)を 1 つの Instance だけに行った。
- ノードが突然止まったときの記録(`unknown` になる見込み)。単体テストだけ。
- 変化が途切れないほど Workload が多いときの、watcher と DB の負荷。
