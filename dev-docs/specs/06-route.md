# 段階 6: Route

- 状態: 承認済み(2026-12-23。利用者が承認を Claude に任せ、レビューして直した上で承認した)
- ブランチ: `runner/route`(6a: API と DB)、`reconciler/route`(6b: Ingress の反映と状態)
- 元の計画: `dev-docs/plan.md` の段階 6

## 目的

クラスタの外から、ホスト名とパスで Workload の HTTP のポートに届くようにする。

## 決めること

`concepts.md` の「Route」と `openapi.yaml` で決まっていることは、ここに写さない。

| 問い | 決めたこと |
|---|---|
| 使う Ingress コントローラー | Traefik(検証用の k3s と同じ)。Ingress の標準の項目で書き、Traefik だけの注釈は優先順位の1つに絞る。ほかの製品では無視される |
| Ingress の種類の指定 | reconciler の環境変数 `INGRESS_CLASS_NAME`。空ならクラスタの既定 |
| `host` の決まり | 小文字にして保存する DNS の名前(253 文字まで、`.` で区切った各部分は 63 文字まで、2 つ以上の部分)。IP アドレス、ワイルドカード(`*.`)、ポート番号、末尾の `.` は 400 |
| `path` の決まり | 必須。`/` で始まり、使える文字は英数字と `-._~/` だけ。1024 バイトまで。`//` と、`.` か `..` だけの部分は 400。末尾の `/` は取る(`/` を除く)。Traefik は path をルールの文(`PathPrefix(...)`)にそのまま埋め込むので、バッククォートなどを通すと、他の Tenant の host を奪うルールを書けてしまうため、許す文字を並べる形にする |
| 前方一致の単位 | `/` で区切った部分ごと。`/api` は `/api` と `/api/x` に当たり、`/apix` には当たらない。Traefik の `Prefix` は文字列の前方一致なので、Ingress には `Exact` の `/api` と `Prefix` の `/api/` の2つを書く |
| 複数の Route が当たるとき | path の長い方。Traefik はルールの文字数で決めるので、`Exact` が `/` の Route に負けることがある。注釈 `traefik.ingress.kubernetes.io/router.priority` に、1000 + path の長さを書く |
| 向け先が動いていないとき | 503。Traefik は、そのために設定(`allowEmptyServices`)が要る |
| `ready` の判断 | Ingress が今の `generation` で作られていれば `ready`。`routes` に `generation`(runner。付け替えるたびに +1)と `observed_generation`(watcher)を持ち、違う間は `creating` を返す。付け替えた直後に、古い向け先のまま `ready` と返さないため。Ingress には注釈 `launchs.org/route-generation` を付ける |
| 向け先のポートの番号 | 切り替えの途中は、前の版(反映し終わった版、次に新しい順)の、その name の `http` のポートのうち、今の Service が受けているもの。無ければ今の版の番号。同じ name で番号を変えるデプロイの途中で、まだ動いていない番号に向けないため |
| 削除と競合 | Route が向いている Workload の削除、使っているポートを無くすデプロイと巻き戻しは 409。`http` でなくすのも同じ。Workload の行をロックして確かめる。削除を受け付けた Route は数えない(もう通信は要らないため)。その行が残っている間、watcher は Workload の行を消さずに待つ(外部キーがあるため) |
| 同時に同じ host を作る | host ごとの `pg_advisory_xact_lock` で順番にする。排他制約だけだと、2つの挿入が互いを待ってデッドロックになることがあるため。制約は安全網として残す |
| 削除中の Route の host と path | 行が消えるまで使用中とみなす(409) |
| 反映の順番 | reconciler と watcher のどちらも、Route を Workload より前に動かす(付け替えた後の古い向け先を消す前に、Ingress を変えるため) |

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `routes`(`database.md` のとおり。host の排他制約は `btree_gist`。`generation` と `observed_generation` を足す) |
| runner(6a) | Route の作成、取得、一覧、付け替え、削除。Workload の削除とデプロイと巻き戻しの確認 |
| reconciler、watcher(6b) | Ingress を作る、変える、消す。状態 |
| 検証用の環境 | k3s の Traefik を有効にする |

## 受け入れ条件

- [x] (E2E)Route を作ると、その host と path で Workload に届く。path の前方一致で振り分けられる。`/api` の Route は `/apix` に当たらず、短い path でも長い方が勝つ
- [x] (E2E)付け替えると新しい向け先に届く。向け先が `count: 0` なら 503
- [x] (E2E)WebSocket が通る
- [x] (E2E)他の Tenant の host は 409(`host_taken`)、同じ host と path は 409(`route_conflict`)、`job` は 409、`http` でないポートは 400
- [x] (E2E)Route が向いている Workload の削除、ポートを無くすデプロイと巻き戻しは 409。Tenant の削除は全部消える
- [x] (DB)2つの Tenant が同時に同じ host を作ると片方が断られる。Route の作成と向け先の削除が同時でも、宙に浮いた Route が残らない
- [x] `task check` と `task e2e` が通る

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| host と path の決まり(バッククォート、`..`、IP、ワイルドカード) | 決めること | 単体 |
| host の排他、host と path の一意、同時の作成 | `database.md` | DB |
| 向け先の確認(無い、他の Tenant、`job`、削除中、ポート) | `openapi.yaml` | 単体、DB |
| Ingress の形(名前は ID から、`Exact` と `Prefix`、優先順位) | `concepts.md`、決めること | 単体(golden) |
| 番号を変えるデプロイの途中のポート | 決めること | 単体 |
| 付け替えた直後は `creating`、削除中の Route があると Workload の行を消さない | 決めること | 単体、DB |
| 状態と削除の完了 | 決めること | 単体 |

## やらないこと

- TLS(手前で終端済みの前提)、TCP と UDP の公開、ドメインの所有の確認、メンテナンスページ。

## リスクと注意

- host は先に作った Tenant のものになる。所有の確認は PaaS の仕事。
- 利用者の Workload が、インターネットから届くようになる。通信の制限(Ingress の namespace からだけ許す)が要になる。
- PaaS や実行基盤自身のホスト名も、Tenant の Route に使えてしまう。断るのは PaaS の仕事。
- Route の数の上限は設けない(作るのは PaaS だけのため)。
- 終わった版の Service のポートを消すのは reconciler、`observed_spec_version` を書くのは watcher なので、番号を変えるデプロイの終わりに、最大で数秒、届かないことがある。
