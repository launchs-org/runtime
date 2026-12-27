# 段階 5: Volume

- 状態: 完了(2026-12-23)
- ブランチ: `runner/volume`(5a: API と DB)、`reconciler/volume`(5b: PVC の反映と状態)、`runner/mounts`(5c: Spec の mounts)
- 元の計画: `dev-docs/plan.md` の段階 5

## 目的

Workload を消しても、中身を差し替えても残るデータの入れ物(Volume)を作り、Workload にマウントできるようにする。

## 決めること

`concepts.md` の「Volume」の節と `openapi.yaml` で決まっていることは、ここに写さない。

| 問い | 決めたこと |
|---|---|
| 共有の Volume(`shared: true`)(2026-12-23、利用者) | 受け付ける。本番は Longhorn の予定。検証用の環境では確かめられないので、Longhorn のある環境で手で確かめる |
| ストレージクラス | reconciler の環境変数 `STORAGE_CLASS_NAME`(専有)と `SHARED_STORAGE_CLASS_NAME`(共有)。空なら、クラスタの既定のストレージクラス。検証用の環境は `local-path` |
| 容量を増やせないストレージ | runner は受け付ける(StorageClass を読む権限が無いため)。reconciler の更新が断られたら、`status` は `resizing` のままで、`reason` に「このストレージは容量を増やせません」を出す |
| `ready` の判断 | PVC ができていて、`Bound` か `Pending`(`local-path` は、最初にマウントする Pod ができるまで作られないため)。`Pending` の間の容量の変更は、ディスクができてから反映する(`Pending` の PVC は変えられないため。実装のレビューで分かった) |
| `resizing` の判断 | PVC の実際の容量(`status.capacity`)が `size_gib` より小さい間。`Bound` でない PVC は、要求の大きさで判断する |
| `job` の mounts | 使える(データの投入やマイグレーションのため)。専有の Volume の決まりは `long_running` と同じ。終わった job は数えない |
| `path` の決まり | 絶対パス。`/` そのもの、`..`、同じ Spec の中の同じ path と、files との重なりは 400(mounts どうしの入れ子は許す。読み取り専用のつなぎ先の中には置けない)。個数は 10 まで |
| 削除 | マウントしている Workload(今の版。終わった job を除く。削除中の Workload は数える)があれば 409 `volume_in_use`。PVC が消え終わったら行を消す |
| 専有の Volume を使う Workload | `count` は 1 まで(409 `dedicated_volume_count`)、`strategy: Recreate`。Volume を使う版から使わない版への置き換えも `Recreate` |
| 「使っている」の範囲(レビューで足した) | 今の版か、反映し終わった版(`observed_spec_version`)が使っていれば使用中。切り替えた直後は、古い版の Instance がまだ書いているため |
| 書き込みの権限(レビューで足した) | Volume を使う Pod に `fsGroup: 2000` を付ける(root でないイメージも書けるように)。Longhorn の環境で確かめる |

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `volumes`、`spec_mounts`(`database.md` のとおり) |
| runner(5a) | Volume の作成、取得、一覧、容量の変更、削除。Tenant の合計の上限(`quota_volume_gib`)。名前の一意 |
| reconciler、watcher(5b) | PVC を作る、容量を増やす、消す。`status` と `reason`。ResourceQuota の `requests.storage`(Tenant で反映済みかを確かめる) |
| runner、reconciler(5c) | Spec の `mounts`。作成、デプロイ、巻き戻しでの確認(`volume_not_found`、`volume_in_use`、`dedicated_volume_count`)。Pod へのマウント |
| 文書 | `openapi.yaml`、`api.http`、`architecture.md`、`memory.md`、`operations.md` |

## 受け入れ条件

- [x] (E2E)作ると `ready` になる
- [x] (E2E)マウントした Workload で書いたデータが、再起動と中身の差し替えの後も残る
- [x] (E2E)専有の Volume を2つ目の Workload でマウントすると 409、`count: 2` は 409
- [x] (E2E)専有の Volume を使う Workload の更新は、古い Pod が消えてから新しい Pod が起動する
- [x] (E2E)マウント中の削除は 409。終わった job がマウントしていただけなら削除できる
- [x] (E2E)無い Volume をマウントする Spec は 409。消した Volume を使う版への巻き戻しは 409 で、同じ name で作り直すと巻き戻せる
- [x] (E2E)容量を減らすと 400、合計が上限を超えると 409
- [x] (DB)2つの Workload が同時に専有の Volume をマウントしようとすると、片方が断られる。同時の作成で合計の上限を超えない
- [x] (単体)`path` の決まり、状態の判断、PVC の形
- [x] `task check` と `task e2e` が通る

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 名前、容量の端、`shared` の既定 | `openapi.yaml` | 単体 |
| 合計の上限: ぎりぎりと超過、削除中も数える、同時の作成 | `database.md` | DB |
| 専有の同時マウント、削除とマウントの同時 | `database.md` の「同時の要求の扱い」 | DB(ロックの待ちを確かめる) |
| 使っている Workload の数え方: 古い版だけ、終わった job は入らない | `database.md` の `spec_mounts` | DB |
| `path` の決まり | 決めること | 単体 |
| 状態: `Pending` で `ready`、容量が足りない間は `resizing`、消え終わったら行を消す | 決めること | 単体 |
| PVC と Pod の形(`Recreate`、読み取り専用) | `concepts.md` | 単体(golden) |

## やらないこと

- バックアップ(スナップショット)、StatefulSet、Instance ごとの専用のディスク。

## リスクと注意

- Volume の削除はデータが戻らない。
- ディスクの作成に失敗し続ける場合(ストレージクラスの名前の誤りなど)も、PVC は `Pending` なので `ready` と出る。Event を読まないと区別できない。
- 検証用の環境は `local-path` なので、容量の増加と共有の Volume は E2E で確かめられない(Longhorn のある環境で手で確かめる)。
- DB に行が無い PVC を消す仕組み(段階 9)ができるまで、競合で残った PVC は残る。
