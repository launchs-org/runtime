# 段階 6: Route

- 状態: 下書き
- ブランチ: `runner/route`(6a: API と DB)、`reconciler/route`(6b: Ingress の反映と状態)
- 元の計画: `dev-docs/plan.md` の段階 6

## 目的

クラスタの外から、ホスト名とパスで Workload の HTTP のポートに届くようにする。

## 決めること

`concepts.md` の「Route」と `openapi.yaml` で決まっていることは、ここに写さない。

| 問い | 決めたこと |
|---|---|
| 使う Ingress コントローラー | (利用者に聞く) |
| Ingress の種類の指定 | reconciler の環境変数 `INGRESS_CLASS_NAME`。空ならクラスタの既定 |
| `host` の決まり | 小文字にして保存する DNS の名前(253 文字まで)。IP アドレス、ワイルドカード(`*.`)、ポート番号は 400 |
| `path` の決まり | `/` で始まる。2048 バイトまで。`..`、`//`、`?`、`#`、空白は 400。末尾の `/` は取る(`/` を除く) |
| 向け先が動いていないとき | 503。Traefik は、そのために設定(`allowEmptyServices`)が要る |
| `ready` の判断 | Ingress が作られていれば `ready`。コントローラーがアドレスを書くかは製品ごとに違うため |
| 削除と競合 | Route が向いている Workload の削除、使っているポートを無くすデプロイと巻き戻しは 409。Workload の行をロックして確かめる |

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `routes`(`database.md` のとおり。host の排他制約は `btree_gist`) |
| runner(6a) | Route の作成、取得、一覧、付け替え、削除。Workload の削除とデプロイと巻き戻しの確認 |
| reconciler、watcher(6b) | Ingress を作る、変える、消す。状態 |
| 検証用の環境 | k3s の Traefik を有効にする |

## 受け入れ条件

- [ ] (E2E)Route を作ると、その host と path で Workload に届く。path の前方一致で振り分けられる
- [ ] (E2E)付け替えると新しい向け先に届く。向け先が `count: 0` なら 503
- [ ] (E2E)WebSocket が通る
- [ ] (E2E)他の Tenant の host は 409(`host_taken`)、同じ host と path は 409(`route_conflict`)、`job` は 409、`http` でないポートは 400
- [ ] (E2E)Route が向いている Workload の削除、ポートを無くすデプロイと巻き戻しは 409。Tenant の削除は全部消える
- [ ] (DB)2つの Tenant が同時に同じ host を作ると片方が断られる。Route の作成と向け先の削除が同時でも、宙に浮いた Route が残らない
- [ ] `task check` と `task e2e` が通る

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| host と path の決まり | 決めること | 単体 |
| host の排他、host と path の一意、同時の作成 | `database.md` | DB |
| 向け先の確認(無い、他の Tenant、`job`、削除中、ポート) | `openapi.yaml` | 単体、DB |
| Ingress の形(名前は ID から) | `concepts.md` | 単体(golden) |
| 状態と削除の完了 | 決めること | 単体 |

## やらないこと

- TLS(手前で終端済みの前提)、TCP と UDP の公開、ドメインの所有の確認、メンテナンスページ。

## リスクと注意

- host は先に作った Tenant のものになる。所有の確認は PaaS の仕事。
- 利用者の Workload が、インターネットから届くようになる。通信の制限(Ingress の namespace からだけ許す)が要になる。
