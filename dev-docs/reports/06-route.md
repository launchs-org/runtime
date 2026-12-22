# 段階 6: Route の報告書

- 仕様書: `dev-docs/specs/06-route.md`
- PR: 6a(API と DB、#23)、6b(Ingress の反映と状態)
- 日付: 2026-12-23

## まとめ

6a では、Route の API と DB を作り、向け先の Workload を守る決まり(409)を入れた。6b では、reconciler が Ingress を作り、watcher が状態を書き戻し、クラスタの外から届くようにした。

## 仕様書の見直しで直したこと

| 見つけたこと | 確かめ方 | 直し方 |
|---|---|---|
| path にバッククォートを通すと、Traefik のルールに注入でき、他の Tenant の host を奪える | Traefik のソース(`loadRouter`)を読んだ。実際に攻撃はしていない | 使える文字を並べて許す |
| Traefik の `Prefix` は文字列の前方一致で、`/api` が `/apix` にも当たる | 同じくソース | `Exact` と `Prefix` の2つを書き、優先順位を付ける(6b) |
| 付け替えた直後に、古い向け先のまま `ready` と返す | 読んで | `generation` と `observed_generation` |
| 同時に同じ host を作るとデッドロックになり得る | 読んで | host ごとの助言ロック |

## 主な受け入れ条件と、確かめたテスト(6a)

| 確かめたこと | テスト |
|---|---|
| host と path の決まり(注入、IP、ワイルドカード、`..`) | `TestRoute_Address` |
| 付け替えの後は、見直すまで `creating` | `TestRoute_Status`、`TestRouteRepository_Operations` |
| host と path の重なり、他の Tenant の Workload | `TestRouteRepository_Operations` |
| 同時に同じ host を作っても1つの Tenant だけ(本物の PostgreSQL) | `TestRouteRepository_HostConcurrent`、`TestRouteRepository_Constraint` |
| 向け先の削除と同時に作っても、片方だけが通る | `TestRouteRepository_TargetDeletedConcurrently` |
| 向け先の削除、ポートを無くすデプロイと巻き戻しは 409 | `TestRouteRepository_ProtectsTarget` |
| Tenant の削除では断らず、行も一緒に消える | `TestRouteRepository_TenantDeleting` |

## 主な受け入れ条件と、確かめたテスト(6b)

E2E は、検証用の k3s の Traefik を通して呼ぶ(`task e2e` で全部通った。266 秒、1 回)。

| 確かめたこと | テスト |
|---|---|
| 外から届く。`/` の区切りごとの前方一致(`/api` は `/apix` に当たらない)、長い方が勝つ、付け替え、台数 0 で 503 | `TestRoute_Traffic`(E2E) |
| host の取り合い、重なり、`job`、`http` でないポート、向け先の削除とデプロイと巻き戻しの 409、Tenant ごとの削除 | `TestRoute_Conflicts`(E2E) |
| WebSocket の切り替え(101)と、その後の両方向の通信 | `TestRoute_WebSocket`(E2E) |
| Ingress の形、直し方、持ち主の違う Ingress に触らない | `TestRouteClient_Manifest`、`TestRouteClient_ApplyRoute`、`TestRouteClient_Guards` |
| 向け先の版の切り替えの途中のポート、優先順位 | `TestRoute_ServicePort`、`TestRoute_Priority` |
| 状態の判断と、消え終わった行の削除。Route の行がある間は、向け先の行を消さない | `TestIngressObservation_Judge`、watcher の `TestRouteRepository_Operations` |

## レビューの指摘と対応

6a の `/code-review`(medium)は 3 件。

- 付け替えと削除を、更新の時刻が同じだと保存せずに 202 で返すことがあった。中身で比べるように直した(`TestRouteRepository_SameTimestamp`)。
6b の `/code-review`(medium)は 3 件。どれも直した。

- 番号を変えるデプロイが続き、watcher の記録が遅れると、もう Service に無い番号を指し続けた。今の Service が受けている番号から選ぶようにした(`TestRoute_ServicePort`、`TestRouteClient_ExposedPort`)。
- Ingress を作る間に Route が消されると、行の無い入口が残った。作った後にもう一度確かめて消すようにした(`TestRouteClient_CreateRace`)。同じ形は PVC にもあり、行の無いものを消す仕組み(段階 9)で片付ける。
- 付け替えの反映が失敗している間に古い向け先を消すと、外から届かなくなった。Ingress が指している間は消さないようにした(`TestClient_DeleteWorkloadRouted`)。

6a の指摘の、その後:

- 6a だけの間は、Route の行を消すサービスが無かった。6b で watcher が消すようにした。
- 段階 5c の不具合: 反映が終わらないまま版を切り替えると、専有の Volume を別の Workload も使えてしまう。#24 で直した。

## 確かめていないこと

- Traefik 以外の Ingress コントローラー。Traefik のルールへの注入は、ソースを読んで防いだだけで、攻撃はしていない。
- 壊して確かめる(ミューテーション)はしていない。
