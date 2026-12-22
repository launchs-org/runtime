# 段階 5: Volume の報告書

- 仕様書: `dev-docs/specs/05-volume.md`
- PR: #20(5a: API と DB)、#21(5b: PVC と状態)、5c(mounts)
- 日付: 2026-12-23

## まとめ

Volume を作り、Workload にマウントして、再起動と差し替えの後もデータが残るようにした。共有の Volume と容量の増加は、検証用の環境では確かめられない。

## 主な受け入れ条件と、確かめたテスト

| 確かめたこと | テスト |
|---|---|
| 作ると `ready`、減らせない、合計の上限、削除で PVC が消える | `TestVolume_Lifecycle` |
| データが残る、専有の決まり、`Recreate`、増やせない理由 | `TestVolume_MountKeepsData` |
| job の後は削除できる、消した Volume を使う版には作り直すまで戻せない | `TestVolume_JobThenDelete` |
| 同時の作成で合計の上限と専有の決まりを超えない(本物の PostgreSQL) | `TestVolumeRepository_QuotaConcurrent`、`TestWorkloadRepository_MountConcurrent` |

## レビューの指摘と対応

5a の `/code-review`(low)は指摘なし。5b(medium)の 6 件は PR #21 の本文のとおり直した。一番重かったのは、ディスクができる前の容量の変更を「増やせないストレージ」と表示していたこと。

5c(medium)の 5 件も直した: Volume を使わない版に切り替えた直後に、別の Workload が同じ専有の Volume に書けた(反映し終わった版も使用中とみなし、置き換えを `Recreate` にした)、root でないイメージが書けない(`fsGroup`)、作成の送り直しが `volume_in_use` になる、`openapi.yaml` の記載漏れ、エラー文。

後から見つけた不具合(段階 6a のレビューで指摘): 反映が終わらないまま版を切り替えると、途中の版が使っている専有の Volume を、別の Workload もマウントできた。反映が終わるまで、外れた版(`superseded_versions`)の mounts も使用中とみなすようにした(`TestWorkloadRepository_UnsettledMounts`。直す前のコードで落ちることを確かめた)。最初の直しは、すべての版を数えていて、とっくに手放した Volume まで使用中に戻していた。レビュー(low)の指摘で直した。

## 確かめていないこと

- 共有の Volume(ReadWriteMany)と、容量が実際に増えること。Longhorn のある環境で手で確かめる。
- 専有の Volume の「古い Pod が消えてから新しい Pod が起動する」は、Deployment が `Recreate` であることを確かめた。順番そのものは観察していない。
- 別のノードへの付け替え(検証用の環境は 1 ノード)。
- ディスクの作成に失敗し続ける Volume は `ready` と出る。
- `fsGroup` で root でないイメージが書けること(`local-path` は効かないので、Longhorn の環境で)。
- 壊して確かめる(ミューテーション)はしていない。
