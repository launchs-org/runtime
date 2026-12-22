# 段階 6: Route の報告書

- 仕様書: `dev-docs/specs/06-route.md`
- PR: 6a(API と DB)、6b(Ingress の反映と状態)はまだ
- 日付: 2026-12-23

## まとめ

6a では、Route の API と DB を作り、向け先の Workload を守る決まり(409)を入れた。クラスタにはまだ反映しない。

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

## レビューの指摘と対応

6a の `/code-review`(medium)は 3 件。

- 付け替えと削除を、更新の時刻が同じだと保存せずに 202 で返すことがあった。中身で比べるように直した(`TestRouteRepository_SameTimestamp`)。
- 6a だけの間は、Route の行を消すサービスが無い。Route と向け先の Workload を消すと、どちらも `deleting` のまま残る(Tenant ごと消せば消える)。6b で直す。
- 段階 5c の不具合: 反映が終わらないまま版を切り替えると、専有の Volume を別の Workload も使えてしまう。別の PR で直す。

## 確かめていないこと

- クラスタの外から届くこと(6b の E2E で確かめる)。
- 壊して確かめる(ミューテーション)はしていない。
