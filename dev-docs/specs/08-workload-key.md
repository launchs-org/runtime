# 段階 8: Workload の鍵

- 状態: 承認済み(2026-12-23。利用者が承認を Claude に任せ、見直した上で承認した)
- ブランチ: `runner/workload-key`(8a: 権限、認証、回数の制限)、`reconciler/workload-key`(8b: 鍵を作る、渡す、使えなくする)
- 元の計画: `dev-docs/plan.md` の段階 8

## 目的

実行基盤の上で動く Workload が、Spec の `api_permissions` に書いた範囲だけ、実行基盤の API を呼べるようにする。

## 決めること

`concepts.md` の「実行基盤の API の認証」「API の呼び出し回数」、`database.md` の `workload_api_keys`、`openapi.yaml` で決まっていることは、ここに写さない。

| 問い | 決めたこと |
|---|---|
| 権限の無い API | 既定は拒否。API ごとに要る `action` を登録し、登録の無いもの(作成、デプロイ、巻き戻し、削除、Tenant、Volume、Route、Tenant のログ)は、Workload の鍵では常に 403。後で API を足して、書き忘れても、開かない |
| 対象が無い、別の Tenant | どちらも 403。404 と分けると、他の Tenant の ID があるかが分かるため |
| Workload の一覧 | 自分の Tenant だけ。`workload.read` の対象に絞って返す。1つも無ければ 403 |
| `api_permissions` の決まり | 50 個まで。`action` は 4 つのどれか、`workload` は name の決まりに合うものか `*`。同じ組の重複は 400。対象の Workload がまだ無くてもよい。`job` でも使える |
| 鍵の文字列 | `lk_<鍵の ID>_<32 バイトの base64url>`。後ろは、鍵の ID を `SECRET_ENCRYPTION_KEY` から導いた鍵で HMAC-SHA256 にしたもの(ランダムにはしない)。reconciler は Secret を読めないので、ランダムだと、行を書いた後に Secret を作れなかったときや、Secret が消されたときに、同じ鍵を渡し直せないため。暗号化の鍵を持つ人は、もともと全部の秘密の値を読めるので、強さは変わらない |
| 作る順番 | DB に行(ハッシュ)を書く → Secret を作る(`AlreadyExists` なら作ってあるとみなす)→ Pod のひな形に入れる。導き直した鍵のハッシュが行と違えば(暗号化の鍵が変わった)、失敗にして、ログに出す |
| 使える鍵の数 | Workload と版の組ごとに1つ(`revoked_at` が NULL の行の部分一意索引)。リーダーが重なっても、2つできない |
| 使えなくする時期 | 今の版でなく、その版の Instance が(消えている途中も含めて)無く、**今の版への反映が終わっている**とき。反映の途中は、古いひな形の Pod がまた作られることがあるため |
| 終わった `job` の鍵 | 使えない(401)。確かめるときに `finished_at` を見る |
| Workload に渡すもの | `LAUNCHS_API_TOKEN`(Secret から)と `LAUNCHS_API_URL`(reconciler の必須の環境変数 `LAUNCHS_API_URL` の値) |
| 通信の許可 | Tenant ごとに NetworkPolicy `launchs-api` を1つ置き、ラベル `launchs.org/api-access=true` の Pod にだけ、実行基盤の API への通信を許す。ラベルは `api_permissions` のある版の Pod に付ける。宛先は reconciler の必須の環境変数 `LAUNCHS_API_CIDRS`。ポートは URL のもの。クラスタの中に移す段階 10 で、namespace と Pod での指定に変える |
| 回数の制限 | 鍵ごとのトークンバケット(`WORKLOAD_KEY_RATE_LIMIT` 5、`WORKLOAD_KEY_RATE_BURST` 10)。認証を通った後に数える。通らない鍵で、正しい鍵の枠を使い切ったり、数える表を膨らませたりできないようにするため。10 分使われない鍵の分は捨てる |
| ログの追尾 | Workload の鍵では、鍵ごとに同時に 5 本まで(超えたら 429)、1本は 5 分まで(`Last-Event-ID` で続きから)。1つの Workload が runner 全体の枠(200)を使い切るのと、使えなくした鍵でつながり続けるのを防ぐため |

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `workload_api_keys`(`database.md` のとおり。使える鍵の部分一意索引を足す) |
| shared | 鍵の文字列の形、導き方、ハッシュ(reconciler が作り、runner が確かめるため) |
| runner(8a) | `api_permissions` の検証、保存、比較、応答。鍵での認証、権限の確認、回数の制限 |
| reconciler(8b) | 鍵の行、Secret、環境変数、ラベル、NetworkPolicy |
| watcher(8b) | 古い版の鍵を使えなくする |

## 受け入れ条件

- [x] (E2E)`workload.scale` を持つ Workload の中から、対象の台数を変えられる
- [x] (E2E)権限に無い操作、他の Workload、他の Tenant は 403。デプロイは、`api_permissions` があってもなくても 403
- [x] (E2E)新しい版に入れ替わった後、古い版の鍵は 401。巻き戻すと、新しい鍵で使える
- [x] (E2E)Workload を削除すると、その鍵は 401
- [x] (E2E)何度も呼ぶと 429 と `Retry-After`。PaaS の鍵では 429 にならない
- [x] (E2E)`api_permissions` の無い Workload からは、API に届かない
- [x] (単体)すべての API について、Workload の鍵で使えるかと、要る権限が、`openapi.yaml` のとおり
- [x] `task check` と `task e2e` が通る

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 鍵の文字列の形(違う形、短い、ID が UUID でない)、同じ ID なら同じ鍵、暗号化の鍵が違えば違う鍵 | 決めること | 単体 |
| ハッシュ違い、`revoked_at`、削除中の Workload と Tenant、終わった job は 401 | `testing.md`、決めること | 単体、DB |
| 登録した API の一覧と、権限の無い API が 403 | 決めること | 単体(すべてのパスを回す) |
| 対象の name と `*`、他の Tenant、無い ID | `testing.md` | 単体 |
| 権限の並び順だけの違いは同じ中身、権限が変われば新しい版 | `testing.md` | 単体 |
| 時計を進めて、枠が戻る。鍵ごとに別に数える。使わない鍵の分を捨てる | `testing.md` | 単体 |
| 鍵の行の一意、反映の途中では使えなくしない、今の版の鍵は使えなくしない | 決めること | DB、単体 |
| 鍵の Secret と Pod の形、NetworkPolicy | 決めること | 単体(golden) |
| 鍵の平文が、ログ、エラー、DB に出ない | `review.md` | 単体、DB |

## やらないこと

- デプロイや作成を許す権限。PaaS の鍵の種類を増やすこと。暗号化の鍵の入れ替え。

## リスクと注意

- 権限に `*` を付けると、同じ Tenant の秘密でない env も読める(`workload.read`)。
- 回数の制限は認証の後なので、正しい鍵なら、超えた呼び出しでも、DB への問い合わせが1回ある(主キーで引くだけ)。偽の鍵は、鍵の ID から導いた値と比べて、DB を見ずに 401 にする。
- 制限は runner の1台ごと(`concepts.md` のとおり)。
