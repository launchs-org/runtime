# 段階 1: Tenant

- 状態: 完了(2026-12-22、PR #8)
- ブランチ: `runner/tenant`
- 元の計画: `dev-docs/plan.md` の段階 1

## 目的

PaaS が Tenant(= namespace)を作り、上限を変え、中身ごと消せるようにする。runner が DB に書き、reconciler が namespace、NetworkPolicy、ResourceQuota を作り、watcher が使える状態になったこと(と、消え終わったこと)を DB に書き戻す。段階 0 で作った 3 つのサービスの分担(`dev-docs/concepts.md` の「状態の合わせ方」)を、初めて実際のリソースで動かす。

## 決めること

| 問い | 決めたこと |
|---|---|
| 上限を省いたときの既定値 | 小さめにする(2026-12-21)。CPU 2000、メモリ 4096MiB、一時的なディスク 10240MiB、Volume 50GiB、Workload 10個。環境変数 `DEFAULT_QUOTA_CPU_MILLIS`、`DEFAULT_QUOTA_MEMORY_MIB`、`DEFAULT_QUOTA_EPHEMERAL_STORAGE_MIB`、`DEFAULT_QUOTA_VOLUME_GIB`、`DEFAULT_QUOTA_WORKLOADS`(runner)で変えられる。作った時点の値を DB に保存し、後で既定値を変えても作った Tenant は変わらない(`database.md`) |
| `INGRESS_NAMESPACE` | 必須にする(2026-12-21)。無ければ reconciler は起動しない。検証用の k3s は Traefik が kube-system にあるので、compose が `kube-system` を渡す |
| `EGRESS_BLOCKED_CIDRS` | 必須(`concepts.md`)。メタデータ `169.254.169.254/32` は指定が無くても常に塞ぐ。検証用の環境では、Pod の `10.42.0.0/16`、Service の `10.43.0.0/16`、Docker のネットワーク(compose で `172.28.0.0/16` に固定)を渡す |
| ID と namespace の名前 | ID は UUID v7(runner が発行)。namespace は `t-` + ID(`database.md`) |
| 状態の決め方 | API の `status` は `database.md` の順(`delete_requested_at` があれば `deleting`、`status` 列があればそれ、無ければ `creating`)。`ready` にするのは watcher だけで、namespace があって消している途中でなく(Terminating でない)、ResourceQuota と NetworkPolicy があるとき |
| 削除の流れ | runner が `delete_requested_at` を入れる(2回目も 202)。reconciler が namespace を消す。watcher が namespace の無いことを確かめて行を消す(中の行は CASCADE)。消え終わると 404 |
| 一覧 | 並びは作った順(`created_at`、`id`)。`cursor` は中身を見せない文字列(作った時刻と ID を符号化したもの)。`limit` は 1〜500、既定 100(`openapi.yaml`) |
| 上限の値の範囲 | 各項目は 0 以上、`int32` の範囲まで。0 は許す(その Tenant では何も作れなくなる) |
| name | 1〜255 文字(前後の空白は削る)。重複してよい(`concepts.md`) |
| 反映の間隔 | reconciler と watcher の間隔は、検証用の環境では 1 秒にする(E2E を速くするため。`RECONCILE_INTERVAL` と `WATCH_INTERVAL`) |
| 作り直しの判断 | namespace、NetworkPolicy、ResourceQuota には、manifest のハッシュを注釈 `launchs.org/manifest-hash` に付ける。ハッシュが違えば、`resourceVersion` 付きの `update` で置き換える(`patch` は使わない) |

## 作るもの

| 層 | ファイル | 中身 |
|---|---|---|
| migrate | `migrate/migration` の 00002_tenants.sql | `tenants` テーブル(`database.md` の表のとおり。`namespace` は UNIQUE、`(created_at, id)` のインデックス) |
| runner model | `runner/src/tenant/model` の tenant.go ほか | `Tenant`、`TenantID`、`TenantName`、`Quota`(コンストラクタで検証)、`DefaultQuota`、状態の導出(`Status()`) |
| runner service | `runner/src/tenant/service` の tenant.go ほか | 作成(既定値の補完)、一覧、取得、変更(行をロックして、削除中は `ErrDeleting`)、削除 |
| runner controller | `runner/src/tenant/controller` の tenant.go ほか | `POST/GET /api/v1/tenants`、`GET/PATCH/DELETE /api/v1/tenants/{tenant_id}`。エラーの `code` への対応 |
| runner repository | `runner/src/tenant/repository` の tenant.go | `tenants` の行(runner が書く列だけ)。一覧の cursor |
| runner config | `runner/src/config` | `DEFAULT_QUOTA_*` |
| reconciler model | `reconciler/src/tenant/model` の tenant.go、`reconciler/src/base/rule` の network.go | 反映するべき Tenant の姿(`Tenant`)と、通信の制限の決まり(`NetworkRules`。範囲の検証、メタデータを必ず加える) |
| reconciler service | `reconciler/src/tenant/service` の tenant.go | Step `tenant`: 行を読み、作る・置き換える・消す(`shared/service` の `Step`) |
| reconciler cluster | `reconciler/src/tenant/cluster` の tenant.go、tenant_manifest.go | namespace、NetworkPolicy、ResourceQuota の manifest の組み立て(層の規則で、`model` は `k8s.io` を使えないので、cluster に置く)とハッシュ、get、create、update、delete |
| reconciler repository | `reconciler/src/tenant/repository` の tenant.go | `tenants` の読み出し(列は書かない) |
| reconciler config | `reconciler/src/config` | `EGRESS_BLOCKED_CIDRS`(必須)、`INGRESS_NAMESPACE`(必須) |
| watcher model | `watcher/src/tenant/model` の tenant_status.go | 状態の判断(`Judge`): namespace、ResourceQuota、NetworkPolicy の有無と phase から `creating` か `ready` と理由 |
| watcher service | `watcher/src/tenant/service` の tenant.go | Step `tenant`: 状態を DB に書き戻す。削除中で namespace が無ければ行を消す |
| watcher cluster | `watcher/src/tenant/cluster` の tenant.go | namespace、ResourceQuota、NetworkPolicy の読み出し |
| watcher repository | `watcher/src/tenant/repository` の tenant.go | `status` と `reason` の書き込み(watcher が書く列だけ)、行の削除 |
| 検証用の環境 | `compose.k3s.yaml` | Docker のネットワークを `172.28.0.0/16` に固定。`EGRESS_BLOCKED_CIDRS`、`INGRESS_NAMESPACE`、`RECONCILE_INTERVAL` |
| E2E | `e2e` の tenant_test.go と補助 | Tenant を作って消す関数(`createTenant`、`deleteTenant`、`waitTenantReady`)、下の E2E |
| ドキュメント | `openapi.yaml`、`api.http`、`architecture.md`、`memory.md`、`testing.md`、`plan.md` | API と実装の突き合わせ、サービスの表 |

## 受け入れ条件

- [x] (E2E)JSON でない本文は 415(`unsupported_media_type`)、知らない項目は 400(`invalid_request`)
- [x] (E2E)作ると 202 で `creating`、しばらくして `ready` になる
- [x] (E2E)namespace に `pod-security.kubernetes.io/enforce=baseline` と `launchs.org/tenant-id` と `app.kubernetes.io/managed-by=runner` が付く
- [x] (E2E)ResourceQuota に、指定した上限が入っている。省いた項目は既定値
- [x] (E2E)上限を変えると、ResourceQuota も変わる
- [x] (E2E)一覧と取得で同じ内容が返る。`limit` と `cursor` で区切れる
- [x] (E2E)削除すると `deleting` になり、namespace が消えた後で 404 になる
- [x] (E2E)削除中の Tenant の変更は 409(`deleting`)
- [x] (DB のテスト)Tenant の作成、変更、削除の指示、一覧の cursor が、本物の PostgreSQL で動く
- [x] (DB のテスト)runner の repository は watcher の列(`status`、`reason`)を書かず、watcher の repository は runner の列を書かない
- [x] (単体テスト)manifest が正解のファイルと一致する
- [x] (単体テスト)状態の判断(`Judge`)と、状態の導出(`Status()`)
- [x] `task check` と `task e2e` が通る

## テストケース

確かめる仕様は、`concepts.md` の「Tenant」「状態の合わせ方」「削除」、`database.md` の「tenants」「状態と削除の列の分け方」、`openapi.yaml` の Tenant の節、`rbac.md`、上の「決めること」。

### runner model

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| name は 1〜255 文字で通る。空、空白だけ、256 文字は断る。前後の空白は削る | 決めること「name」 | 単体 |
| 上限は 0 以上で通る。負の値と、`int32` を超える値は断り、項目名が分かる | 決めること「上限の値の範囲」 | 単体 |
| 上限を省いた項目に、環境変数の既定値が入る。指定した項目は変わらない | `testing.md` の「Tenant」 | 単体 |
| namespace は `t-` + ID。ID は UUID v7(作った順に並ぶ) | 決めること「ID と namespace の名前」 | 単体 |
| 状態: `delete_requested_at` があれば `status` に関係なく `deleting`。`status` が NULL なら `creating`。`ready` は `ready` | `database.md` の「状態と削除の列の分け方」 | 単体 |
| 変更: 送った項目だけが変わり、送らなかった項目(quota の中の項目も)は変わらない | `openapi.yaml` の PATCH | 単体 |
| cursor を符号化して戻すと元に戻る。壊れた文字列は断る | 決めること「一覧」 | 単体 |

### runner service

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 作成: 既定値を補って保存し、`creating` の Tenant を返す。`status` 列は書かない | `database.md`(`status` は watcher の列) | 単体(fake) |
| 変更: 行をロックして読み、削除中なら `ErrDeleting`、無ければ `ErrNotFound`、あれば保存する | `openapi.yaml`、`database.md` の「同時の要求の扱い」 | 単体(fake) |
| 削除: `delete_requested_at` を入れる。削除中にもう一度呼んでも、そのまま成功。無ければ `ErrNotFound` | `openapi.yaml` の DELETE | 単体(fake) |
| 取得、一覧: 削除中でも返す(`deleting`)。無ければ `ErrNotFound` | 決めること「削除の流れ」 | 単体(fake) |
| repository の失敗は、包んで返す(`code` を作らない) | `conventions.md` のエラー | 単体(fake) |

### runner controller

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 作成は 202 と Tenant の JSON。`Content-Type` が JSON でなければ 415、知らない項目や型の違いは 400(`details` に項目) | `openapi.yaml`、`testing.md` の controller | 単体 |
| 取得は 200、無ければ 404(`not_found`)。ID が UUID でなければ 404 | `openapi.yaml` | 単体 |
| 変更は 202。削除中は 409(`deleting`)。本文が空(`minProperties: 1`)なら 400 | 同上 | 単体 |
| 削除は 202(削除中の Tenant も 202)、無ければ 404 | 同上 | 単体 |
| 一覧: `limit` が 0 や 501 なら 400。`next_cursor` を渡すと続きが返り、最後は `null` | 同上 | 単体 |
| 鍵が無い、違う鍵は 401(既存の認証が Tenant の API にも効く) | `testing.md` の controller | 単体 |
| 応答の項目が `openapi.yaml` の Tenant と同じ(`id`、`name`、`status`、`reason`、`quota`、`created_at`) | `openapi.yaml` | 単体 |

### runner repository(本物の PostgreSQL)

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 作った Tenant を読める。`namespace` は一意(重複は断る) | `database.md` の「tenants」 | DB |
| name が同じ Tenant を2つ作れる | `concepts.md`(name は重複してよい) | DB |
| 変更は `updated_at` を進め、`status` と `reason` と `delete_requested_at` に触れない | `database.md`(列を書くサービス) | DB |
| 削除の指示は `delete_requested_at` だけを入れ、2回目は最初の時刻を変えない | 決めること「削除の流れ」 | DB |
| 一覧は作った順。cursor で区切ると、重複も抜けも無く最後まで読める。同じ時刻の行があっても順番が決まる | 決めること「一覧」 | DB |
| 変更の確認と書き込みは1つのトランザクションで、行を `FOR UPDATE` でロックする | `database.md` の「同時の要求の扱い」 | DB(2つの変更を同時に動かす) |
| 発行する SQL が、watcher の列(`status`、`reason`)を UPDATE しない | `testing.md` の「列を書くサービスの決まり」 | DB |

### reconciler model(manifest)

正解のファイル(`testdata/*.yaml`)と比べる(`testing.md` の cluster)。

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| namespace: ラベル `launchs.org/tenant-id`、`app.kubernetes.io/managed-by=runner`、`pod-security.kubernetes.io/enforce=baseline`、注釈 `launchs.org/manifest-hash` | `concepts.md` の「Tenant」、`database.md` のラベル | 単体(正解の YAML) |
| NetworkPolicy: 受けるのは同じ namespace と Ingress コントローラーの namespace だけ。出るのは DNS、同じ namespace、インターネット(塞ぐ範囲とメタデータを除く)だけ | `concepts.md` の「Tenant」 | 単体(正解の YAML) |
| メタデータ `169.254.169.254/32` は、指定が無くても必ず塞ぐ範囲に入る。指定した範囲が `except` に入る | 決めること「`EGRESS_BLOCKED_CIDRS`」 | 単体 |
| ResourceQuota: `requests.cpu`(`limits.cpu` は使わない)、`requests.memory`、`requests.ephemeral-storage`、`requests.storage`。単位は `m`、`Mi`、`Gi` | `concepts.md`(CPU は確保量だけ) | 単体(正解の YAML) |
| 同じ入力なら同じハッシュ。上限を変えるとハッシュが変わる。ラベルの順など、意味の無い違いでは変わらない | 決めること「作り直しの判断」 | 単体 |
| ResourceQuota と NetworkPolicy に、`managed-by` と `tenant-id` のラベルが付く | `database.md` のラベル | 単体 |

### reconciler service と cluster

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 行はあるが namespace が無ければ、3つを作る(namespace を先に) | `concepts.md` の「状態の合わせ方」 | 単体(fake の cluster) |
| すでにあり、ハッシュが同じなら何もしない。違えば `update`(`resourceVersion` 付き)で置き換える | 決めること「作り直しの判断」 | 単体(fake) |
| `AlreadyExists` が返ったら、作ってあるものとして続ける(二重のリーダーでも壊れない) | `concepts.md` の「リーダーの選出」 | 単体(fake) |
| `update` が `Conflict` で失敗したら、エラーを返して次の回でやり直す | 同上 | 単体(fake) |
| 削除中の行は、namespace を消す。すでに無ければ何もしない | 決めること「削除の流れ」 | 単体(fake) |
| 1つの Tenant の失敗で、他の Tenant の反映が止まらない | `shared/service` の Loop の決まり | 単体(fake) |
| patch を使わない(client-go の偽物が受けた操作に `patch` が無い) | `rbac.md`、`conventions.md` | 単体(`clientset.Actions()`) |
| cluster: client-go の偽物で、get、create、update、delete が期待どおりの種類と namespace に出る | `rbac.md` | 単体 |
| config: `EGRESS_BLOCKED_CIDRS` が無い、CIDR の形が違う、`INGRESS_NAMESPACE` が無いと、名前を出して失敗する | 決めること | 単体 |

### watcher model と service

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| `Judge`: namespace が Active で、ResourceQuota と NetworkPolicy がそろえば `ready`、理由なし | `database.md`(`status` は watcher) | 単体 |
| `Judge`: どれかが無ければ `creating`、理由に足りないものを書く | 同上 | 単体 |
| `Judge`: namespace が Terminating なら `creating` ではなく、理由に「消している途中」と書く(削除指示が無くても) | 同上 | 単体 |
| 状態が今の `status` と同じなら書かない(無駄な書き込みをしない) | 同上 | 単体(fake) |
| 削除の指示があり、namespace が無ければ、行を消す。namespace が残っていれば消さない | 決めること「削除の流れ」 | 単体(fake) |
| 削除の指示が無いのに namespace が無い行は、`creating` のまま(消さない) | 同上(消すのは削除の指示があるときだけ) | 単体(fake) |
| watcher は Kubernetes に書き込まない(get、list だけ) | `rbac.md` | 単体(偽物が受けた操作) |
| repository: `status` と `reason` だけを更新し、runner の列に触れない。行の削除で、中の行も CASCADE で消える | `database.md` | DB |

### E2E

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 本文が JSON でない作成は 415、知らない項目は 400 | 受け入れ条件 | E2E |
| 作ると 202 で `creating`、`ready` になる(条件で待つ) | 受け入れ条件 | E2E |
| namespace のラベル(`baseline`、`tenant-id`、`managed-by`)を、kubeconfig で読んで確かめる | 受け入れ条件 | E2E |
| ResourceQuota の値が、指定した上限と、省いた項目の既定値になっている | 受け入れ条件 | E2E |
| 上限を PATCH すると、ResourceQuota が変わる | 受け入れ条件 | E2E |
| NetworkPolicy が namespace にある(中身の効きは、Workload を動かせる段階 2 で確かめる) | `plan.md` の通信の制限 | E2E |
| 一覧と取得が同じ内容。3つ作って `limit=2` で区切ると、`cursor` で最後まで重複なく読める | 受け入れ条件 | E2E |
| 削除すると `deleting`、namespace が消えた後で 404 | 受け入れ条件 | E2E |
| 削除中の PATCH は 409(`deleting`) | 受け入れ条件 | E2E |
| テストごとに自分の Tenant を作り、最後に消す(`t.Cleanup`)。残った Tenant が無い | `plan.md` の「E2E テスト」 | E2E |

## やらないこと

- Workload、Volume、Route(段階 2 以降)。Tenant の削除が中身ごと消すこと(namespace ごと消すので、中身が無くても動く)。
- NetworkPolicy の効きの確認(同じ Tenant の中には届く、他の Tenant には届かない、API サーバーとメタデータには届かない、DNS が引ける)。Workload を動かせる段階 2 で確かめる。
- Workload の数の上限(`quota_workloads`)を数えて断ること。値は保存するが、数えるのは Workload を作る段階 2。
- DB に行が無い namespace(孤児)の削除(段階 9)。作り方の移行(manifest のハッシュの比較で全部を置き換える処理)も段階 9。ここでは、Tenant ごとに、ハッシュが違えば置き換えるところまで。
- Workload の鍵(Tenant の API は PaaS の鍵だけ。鍵の作り方は段階 8)。
- ログと、Tenant を消したときのログの削除(段階 7)。
- RBAC の manifest(段階 10)。

## リスクと注意

- 段階 0 で空だった reconciler と watcher の Step に、初めて仕事が入る。リーダーが二重になったときに壊れないよう、作成は `AlreadyExists`、更新は `resourceVersion` 付き、DB の更新は同じ値なら書かない形にする。
- namespace の削除は非同期(Terminating の間は同じ名前で作れない)。Tenant の ID は毎回違うので、名前の衝突は起きない。
- `EGRESS_BLOCKED_CIDRS` に Service の範囲(`10.43.0.0/16`)を入れても、DNS が引けるように、DNS への通信は namespace と Pod のラベルで別に許す。効きは段階 2 で確かめる。
- ResourceQuota に `requests.*` を使うので、Pod に requests が無いと作れない。Workload を作る段階 2 で、必ず requests を付ける。
- 上限を使っている量より下げても、動いているものは止まらない(Kubernetes の ResourceQuota の挙動)。
- 検証用の k3s のイメージ(1.34)では、NetworkPolicy は組み込みの kube-router が効かせる。manifest の形は、他の CNI(Calico など)でも通る標準の形だけを使う。
- reconciler が一覧を読んだ後に、watcher が行を消すと、reconciler が namespace を作り直して、DB に行の無い namespace が残ることがある(孤児)。段階 9 の孤児の削除で消す。
- Ingress コントローラーの namespace からの通信は、その namespace の全 Pod に許す(Pod までは絞らない)。その namespace には、Ingress コントローラーだけを置く(検証用の k3s は kube-system なので、他の Pod も届く)。
- NetworkPolicy と ResourceQuota は、注釈のハッシュに加えて中身(Spec)も比べる。手で書き換えられても、次の回で元に戻る。
- IPv6 の Pod と Service の範囲、IPv6 のメタデータは、`EGRESS_BLOCKED_CIDRS` に書かないと塞がらない(デュアルスタックのクラスタでは必ず書く)。
- reconciler が一覧を読んだ後に watcher が行を消すと、namespace が作り直されて、DB に行の無い namespace が残ることがある(孤児)。段階 9 の孤児の削除で消す。
- 毎回の反映で、Tenant ごとに Kubernetes を 3 回読む(reconciler と watcher のそれぞれ)。Tenant が増えたら informer にして負荷を減らす(段階 9 以降)。
- E2E が増えて遅くなる。reconciler と watcher の間隔を 1 秒にして、待ちを短くする。
