# 段階 10: クラスタの中で動かす の報告書

- 仕様書: `dev-docs/specs/10-in-cluster.md`
- 日付: 2026-12-23

## まとめ

実行基盤を k3s の中で、`rbac.md` の権限だけで動かし、段階 0 から 9 の E2E が全部通った。権限の不足は 1 つも見つからなかった。

## 自動の確認

| 確認 | 結果 | どのコミットで |
|---|---|---|
| `task check` | 通った | この報告書を足す前の、同じ中身 |
| `task e2e` | 通った(377 秒、1 回) | 同上。9a と 9b のレビューの直しは、まだ入っていない |
| `task k3s:up` の 2 回目(更新の手順) | 通った。その後の `TestPlatform_Network`、`TestRBAC_*`、`TestDowntime_*` も通った | 同上 |

## 受け入れ条件と、確かめたテスト

| 受け入れ条件 | テスト |
|---|---|
| 段階 0 から 9 の E2E が、k3s の中の実行基盤で通る | E2E の全部 |
| できることが、`rbac.md` の表とちょうど同じ | `TestRBAC_ExactlyTheTable`(種類 40 × 操作 9 を、6 つの ServiceAccount で) |
| logger と Fluent Bit に届かない。`api_permissions` を持つ Workload だけが runner に届く | `TestPlatform_Network`、`TestAPIKey_FromInside` |
| API の宛先は、ちょうど1つだけ | `TestConfig_LoadAPINamespace` |
| namespace で許す NetworkPolicy の形 | `TestAPIKeyManifest_Golden` |

## 壊して確かめたもの(ミューテーション)

| 壊したもの | 落ちたテスト |
|---|---|
| NetworkPolicy `deny-ingress` を消す | `TestPlatform_Network`(Tenant でない namespace から Fluent Bit に届いた) |
| watcher に Secret を読む権限を足す | `TestRBAC_ExactlyTheTable` の watcher |

## レビューの指摘と対応

| 見つけ方 | 重さ | 指摘 | 対応 |
|---|---|---|---|
| /code-review(medium) | 必須 | `apply.sh` が作り方の移行を 5 分で打ち切り、正常に進んでいてもサービスが止まったままになる | 待つ上限を Job ごとに渡し、移行は 4 時間にした |
| 同上 | 必須 | 2 台ずつだと DB の接続が最大 144 になり、PostgreSQL の既定(100)を超える | 要る `max_connections`(250 以上)を `operations.md` とガイドに書いた |
| 同上 | 必須 | `task service:new` で足したサービスが検証用の k3s に入らず、確認も通ってしまう | 足す場所を直し、`tools/checks` が `PLATFORM_IMAGES` と `images` も見る |
| 同上 | 必須 | 止まる Pod がすぐ待ち受けを閉じるので、その間の接続が断られる | runner と logger に `preStop` の sleep(5 秒) |
| 同上 | 推奨 | `base` のイメージの名前が、公開のレジストリの名前として読める | 取得できない `launchs.invalid/...` にした |
| E2E(9a〜10 を合わせた 1 回) | 必須 | Collector のログが溜まり、読むテスト 3 つが時間切れで落ちた | ログの大きさに上限を付け、最近の分だけを読む |

## 確かめていないこと

- gVisor などの RuntimeClass を指定した動き。
- Longhorn での、共有の Volume、容量の追加。
- 2 台以上のときの、リーダーの交代(Pod を消したとき)。検証用は 1 台で動かしている。
- reconciler、watcher、migrate に届かないこと。待ち受けるポートが無いので、`TestPlatform_Network` では見ていない(`deny-ingress` は掛かっている)。
- 本番のクラスタと CNI での動き。
