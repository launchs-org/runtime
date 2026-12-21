# 段階 2: Workload(long_running の基本)

- 状態: 承認済み(2026-12-22。利用者から、仕様の確認を含めて任されたので、Claude が決めた。決めた点は「決めること」にある)
- ブランチ: `runner/workload`(2a: runner と DB)、続けて `reconciler/workload`(2b: reconciler、watcher、E2E)
- 元の計画: `dev-docs/plan.md` の段階 2

## 目的

PaaS が Tenant の中に `long_running` の Workload を作り、台数を変え、消せるようにする。中身(Spec)は v1 だけで、版の切り替え、巻き戻し、再起動、失敗の判断は段階 3 で作る。

PR は2つに分ける。2a を取り込んだ時点では、API は DB に書くだけで、クラスタには何も作られない(`status` は `progressing` のまま)。2b で反映と書き戻しがつながる。

## 決めること

| 問い | 決めたこと |
|---|---|
| まだ作らない項目が送られたとき | 黙って捨てず、400(`invalid_request`、`details` に項目名)で「まだ使えません」と返す。対象: `type: job`(段階 4)、`spec.health_check`(段階 3)、空でない `spec.mounts`(段階 5)、空でない `spec.api_permissions`(段階 8)、`spec.image_pull_auth`(後)。空の配列は通す。`retries` と `timeout_seconds` は `long_running` では常に 400 |
| 暗号化の鍵 | 環境変数 `SECRET_ENCRYPTION_KEY`(base64 で 32 バイト。runner と reconciler で必須、同じ値)。鍵の ID は、鍵の SHA-256 の先頭 8 バイトの 16 進数にする。ID を別に設定させると、鍵と食い違う設定ができてしまうため。鍵は無作為な 32 バイトなので、ハッシュの一部が見えても鍵は分からない |
| 暗号化のコードの置き場所 | `shared/secret`。runner(暗号化。段階 3 では復号も)と reconciler(復号)の両方が使うため |
| レジストリへの問い合わせ | `runner/src/registry`(新しいパッケージ。service は interface で受け取る)。`github.com/google/go-containerregistry` を使う(トークンの取得、省略形の補完、マルチアーキテクチャの index の digest を任せられる)。認証なし、上限時間は 10 秒 |
| レジストリの答えの分け方 | 404 と 401 と 403 は `image_not_found`(400)。Docker Hub は、無いイメージに 401 を返すため。429、5xx、時間切れ、接続の失敗は `registry_unavailable`(502)。イメージの書き方が不正なら `invalid_request`(400、`spec.image`) |
| `image_digest` の形 | `docker.io/library/nginx@sha256:...` のように、レジストリ名から書く。タグと digest の両方が書かれていれば digest を使う。digest で指定されていれば問い合わせない |
| `count` の必須 | `long_running` で省くと 400。上限は `MAX_COUNT` |
| Workload の数の上限 | DB の行を数える(削除中も、消え終わるまで数える)。Tenant の行を `FOR UPDATE` でロックして数える |
| Tenant が削除中のとき | 中の Workload の作成と変更は 409(`deleting`)。取得すると `status` は `deleting`。Workload の削除は 202。Tenant が `creating` の間は作成できる(反映は reconciler が Tenant の用意を待つ) |
| Workload の一覧 | Tenant が無ければ 404。並びと cursor は Tenant の一覧と同じ(`created_at`、`id`) |
| Spec の一覧 | `GET /workloads/{id}/specs` も作る(版の新しい順。cursor は版)。段階 2 では v1 だけが返る |
| ポート | name は Workload の name と同じ決まり。name の重複は 400。番号と L4 のプロトコル(`http` と `tcp` は同じ TCP)の組の重複も 400。50 個まで。Kubernetes のコンテナのポート名は 15 文字までなので、コンテナ側には名前を付けず、Service のポートにだけ名前を付け、`targetPort` は番号にする |
| env の name | Kubernetes の従来の決まり(英字、数字、`-`、`_`、`.`。数字で始まらない。1〜253 文字)。重複は 400。`LAUNCHS_` で始まる名前は、実行基盤が使うので 400(段階 8 の `LAUNCHS_API_TOKEN` などを上書きされないようにするため)。1000 個まで |
| files の path | 絶対パスで、`path.Clean` した形と同じもの(`..`、`//`、末尾の `/` は 400)。`/`、`:` を含むもの、`/proc` と `/sys` と `/dev` の下は 400。重複と、片方がもう片方の親になる組(`/a` と `/a/b`)も 400。4096 バイトまで、100 個まで |
| 文字列の NUL | command、args、env、files、image のどこでも 400。PostgreSQL の `jsonb` に入らず、環境変数にも入れられないため |
| 1MiB の数え方 | env の value と files の content の、UTF-8 のバイト数の合計(秘密の値は暗号化する前)。ちょうど 1MiB は通る。超えたら 400(`spec_too_large`)。command と args は合わせて 64KiB まで(`invalid_request`) |
| `$(NAME)` の展開 | command と args の `$` は、Kubernetes が env の値に置き換えないよう、`$$` にして渡す。Kubernetes の書き方を API に漏らさず、送られた文字列をそのままコンテナに渡すため |
| 秘密の値の応答 | `secret: true` と name(か path)だけを返す。`value`、`content` の項目そのものを入れない |
| Instance の `state` | Pod が消えている途中か、`phase` が Succeeded なら `terminated`。`phase` が Failed なら `failed`。コンテナが動いていて準備できていれば `running`。待ちの理由が `CrashLoopBackOff`、`ImagePullBackOff`、`ErrImagePull`、`InvalidImageName`、`CreateContainerConfigError`、`CreateContainerError`、`RunContainerError` なら `failed`。それ以外は `starting`。`last_error` は、待ちの理由か、前に終わったときの理由と終了コード。Kubernetes が返す自由文(`message`)は、環境の情報が混ざることがあるので入れない |
| Kubernetes に届かないときの Instance の一覧 | 503(`cluster_unavailable`) |
| Kubernetes のものの名前 | Deployment と Service は Workload の name。版ごとの ConfigMap と Secret は `<name>-v<版>`。中身が無ければ作らない。キーは `env-<番号>`、`file-<番号>`(env の name と path には、ConfigMap のキーに使えない文字があるため) |
| 作っている途中の印 | 初めて作る Deployment は `replicas: 0` で、`launchs.org/manifest-hash` を付けない。ConfigMap と Secret を作ってから、あるべき manifest(ハッシュ付き)に置き換える。途中で落ちても、次の回はハッシュが無いので続きから行う |
| 反映の差の見つけ方 | 注釈のハッシュと、`replicas` の実際の値を比べる(`kubectl scale` で変えられても戻す)。ほかの項目は Kubernetes が既定値を足すので、比べない |
| Tenant の用意ができていないとき | reconciler は、Tenant の `status` が `ready` の間だけ、中の Workload を反映する。通信の制限と上限が無いまま Pod を動かさないため |
| 持ち主の違うもの | 同じ名前の Deployment や Service があっても、`launchs.org/workload-id` が違えば触らずに失敗を返す |
| Pod の安全の設定 | `automountServiceAccountToken: false`、`enableServiceLinks: false`(他の Workload の情報が env に混ざらないように)、`seccompProfile: RuntimeDefault`。RuntimeClass は環境変数 `RUNTIME_CLASS_NAME`(reconciler。空なら付けず、起動時に警告を出す) |
| watcher の判断(段階 2) | `count` が 0 で Pod が残っていなければ `stopped`。全台が今の版で使える状態なら `running` にして `observed_spec_version` を今の版にする。それ以外は `progressing`。`reasons` は空の配列。`degraded` と理由は段階 3 |
| `count` を変えたとき | 台数がそろうまで `progressing`、そろうと `running`。`observed_spec_version` は変わらない |
| E2E で中身を確かめる方法 | `job` は段階 4 なので、env と files を標準出力に出す `long_running` の Workload を動かし、検証用の kubeconfig で Pod のログを読む |

## 作るもの

### 2a: runner と DB

| 層 | ファイル | 中身 |
|---|---|---|
| migrate | `migrate/migration` の 00003_workloads.sql | `workloads`、`specs`(`dev-docs/database.md` の表のとおり。CHECK、`(id, spec_version)` の遅延する外部キー、`(tenant_id, created_at, id)` のインデックス)。`spec_mounts` は段階 5、`workload_api_keys` は段階 8 |
| shared model | `shared/model` の workload.go ほか | `WorkloadID`、`WorkloadType`、状態の値、ラベル(`launchs.org/workload-id`、`launchs.org/spec-version`) |
| shared | `shared/secret` | AES-GCM の暗号化と復号、鍵の読み込みと鍵の ID |
| runner model | `runner/src/model` の workload.go、spec.go、env.go、file.go、port.go、resources.go、name.go、limits.go、instance.go ほか | 値の型と検証、状態の導出、`internal_address`、台数の変更、削除の受け付け |
| runner service | `runner/src/service` の workload.go ほか | 作成、一覧、取得、台数の変更、削除、Spec の取得と一覧、Instance の一覧 |
| runner registry | `runner/src/registry` | digest への固定 |
| runner repository | `runner/src/repository` の workload.go、spec.go ほか | `workloads` と `specs`(runner の列だけ)。秘密の値の暗号化は service で済ませ、repository は暗号文だけを扱う |
| runner cluster | `runner/src/cluster` の instance.go | Pod の一覧から `Instance` を作る |
| runner controller | `runner/src/controller` の workload.go、spec.go、instance.go ほか | API と、エラーの `code` への対応 |
| runner config | `runner/src/config` | `SECRET_ENCRYPTION_KEY`、`MAX_COUNT`、`MAX_CPU_MILLIS`、`MAX_MEMORY_MIB`、`MAX_EPHEMERAL_STORAGE_MIB`、`MAX_DEPLOY_TIMEOUT_SECONDS`(既定は `dev-docs/concepts.md` の「指定できる値の上限」) |
| 環境 | `compose.yaml`、`compose.k3s.yaml` | `SECRET_ENCRYPTION_KEY`(compose.yaml は既定値なし。検証用は固定の値)、`MAX_*` |
| ドキュメント | `openapi.yaml`、`api.http`、`architecture.md`、`memory.md` | まだ使えない項目を openapi の説明に書く |

### 2b: reconciler、watcher、E2E

| 層 | ファイル | 中身 |
|---|---|---|
| reconciler | `reconciler/src` の model、service、repository、cluster、config | Step `workload`。Deployment、Service、ConfigMap、Secret の作成、置き換え、削除 |
| watcher | `watcher/src` の model、service、repository、cluster | Step `workload`。`status`、`reasons`、`ready_count`、`observed_spec_version` の書き戻し、消え終わった行の削除 |
| E2E | `e2e` の Workload と通信のテスト | 下の E2E と、段階 1 から持ち越した通信の制限 |
| 環境 | `compose.k3s.yaml`、`compose.yaml` | reconciler に `SECRET_ENCRYPTION_KEY`、`RUNTIME_CLASS_NAME` |

## 受け入れ条件

### 2a

- [ ] (単体)Workload と Spec の値の決まりが、上の「決めること」と `openapi.yaml` のとおり
- [ ] (単体)タグが digest に固定される。index は index の digest になる。無いイメージは `image_not_found`、問い合わせの失敗は `registry_unavailable`
- [ ] (単体)秘密の値が、API の応答、ログ、エラーの文に出ない
- [ ] (DB)`specs` に秘密の値が平文で入らない
- [ ] (DB)同じ name は 409、数の上限は同時に作っても守られる、Tenant を消すと中の行も消える
- [ ] (DB)runner は watcher の列を書かない
- [ ] `task check` と `task e2e`(前の段階の分)が通る

### 2b

- [ ] (E2E)`nginx` を `count: 2` で作ると `running`、`ready_count: 2`、`observed_spec_version: 1` になる
- [ ] (E2E)Pod のイメージが `image_digest` と同じ digest で、index の digest である
- [ ] (E2E)上限を超える値、無いイメージ、不正な name は 400
- [ ] (E2E)`count: 0` は `stopped` から始まる。台数を変えると増減し、0 で `stopped` に戻る
- [ ] (E2E)同じ name と、削除中の name は 409(`name_taken`)。消え終わった後は作れる
- [ ] (E2E)env と files が、秘密の値も含めてコンテナに届く。`$(NAME)` を含む args がそのまま届く
- [ ] (E2E)秘密の値が、API の応答と DB の平文に無く、Kubernetes では Secret に入っている
- [ ] (E2E)1MiB を超えると 400(`spec_too_large`)、数の上限を超えると 409(`quota_exceeded`)
- [ ] (E2E)ポートがあると `internal_address` が入り、同じ Tenant から name だけで届く。ポートが無ければ Service が無い
- [ ] (E2E)Instance の一覧に、動いている Pod が版つきで出る
- [ ] (E2E)削除すると Deployment、Service、ConfigMap、Secret が消え、その後で 404 になる
- [ ] (E2E)他の Tenant、kube-system、API サーバー、メタデータに届かない。クラスタの DNS で名前を引ける
- [ ] `task check` と `task e2e` が通る

## テストケース

### 2a

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| name: 1 文字、63 文字は通る。64 文字、大文字、`_`、数字始まり、`-` 終わり、空、末尾の改行は断る | `concepts.md` の「Workload」 | 単体 |
| `count`: 0 と上限は通る。省略、負、上限 + 1 は断る | 「指定できる値の上限」 | 単体 |
| resources: 省くと 250 / 256 / 1024。0、負、上限 + 1 は断る。上限を環境変数で変えられる | 「Spec」「指定できる値の上限」 | 単体 |
| `stop_grace_seconds`: 省くと 30、0 と 300 は通り、301 は断る。`deploy_timeout_seconds`: 省くと 300、0 と上限 + 1 は断る | 「Spec」 | 単体 |
| ポート: 0 と 65536、知らない protocol、name の重複、`http` 80 と `tcp` 80 は断る。`tcp` 53 と `udp` 53 は通る | 決めること | 単体 |
| env と files: 決めることの各条件(名前、`LAUNCHS_`、重複、パスの形、親子、NUL、個数) | 決めること | 単体 |
| 合計がちょうど 1MiB は通り、1 バイト超えると `ErrSpecTooLarge`。マルチバイトの文字はバイト数で数える | `concepts.md` の「Spec」 | 単体 |
| 複数の誤りを、項目の場所(`spec.ports[0].port` など)つきで一度に返す | `openapi.yaml` の Error | 単体 |
| まだ使えない項目はそれぞれ 400 | 決めること | 単体 |
| 状態の導出: 削除中、Tenant が削除中、NULL で `count` が 0 と 1 以上、watcher が書いた値 | `database.md` の「状態と削除の列の分け方」 | 単体 |
| `internal_address`: ポートがあれば `<name>.<namespace>.svc.cluster.local`、無ければ null | `concepts.md` の「ポートと公開」 | 単体 |
| 暗号化: 往復で戻る、2 回で違う暗号文、1 バイト変えると失敗、知らない鍵の ID は失敗、短い暗号文でも panic しない、鍵の長さの誤り(エラーに鍵の値が出ない) | `testing.md` の「秘密の値の暗号化」 | 単体 |
| レジストリ: `testing.md` の「レジストリ」の各ケース。index の digest。digest の指定では通信しない。429 は `registry_unavailable` | 決めること | 単体(`httptest`) |
| service: digest にしてから保存する。Tenant が無ければ、レジストリに問い合わせずに 404。秘密の値だけが暗号化される | `testing.md` の「service」 | 単体(fake) |
| service: 台数の変更、削除(2 回目も同じ時刻のまま)、削除中の変更は 409 になるエラー | `openapi.yaml` | 単体 |
| controller: 番号と `code` の対応。秘密の値が応答に無い。一覧の `limit` と `cursor`。版が数でなければ 404 | `openapi.yaml` | 単体 |
| Instance: Pod の各状態から `state` と `last_error`。別の Workload の Pod は入らない。Kubernetes の失敗は 503 | 決めること | 単体(偽の clientset) |
| repository: name の一意(削除中も、別の Tenant なら可)、v1 を同じトランザクションで作る、無い版はコミットで断る、数の上限ぎりぎりの同時の作成、CASCADE、cursor、runner の列だけを書く、Tenant が削除中なら作れない | `testing.md` の「repository」 | DB |

### 2b

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| Deployment、Service、ConfigMap、Secret の manifest が正解のファイルと一致する。同じ入力から同じハッシュ | `testing.md` の「cluster(manifest の組み立て)」 | 単体(golden) |
| 作る順番(`replicas: 0` → ConfigMap と Secret → 置き換え → Service)。途中で失敗した後の次の回で続きができる。`AlreadyExists` は続ける。Conflict は上書きしない | `rbac.md` の「作る順番」 | 単体(偽の clientset) |
| Secret と ConfigMap を読まない、`patch` を使わない | `rbac.md` | 単体(操作の記録) |
| 持ち主の違うものに触らない。削除は Foreground で、無ければ何もしない | 決めること | 単体 |
| Tenant が `ready` でないか削除中なら反映しない。1 つの失敗で他を止めない | 決めること | 単体(fake)、DB |
| 判断: 全台そろう、一部、古い世代の状態(`observedGeneration` が古い)、作っている途中、`count` 0 で Pod が残っている / いない、Deployment が無い | 決めること | 単体 |
| 削除中で Deployment が無ければ行を消す。読めなければ残す。watcher は自分の列だけを書く | `concepts.md` の「削除」 | 単体、DB |
| 受け入れ条件の E2E | `plan.md` の段階 2 | E2E |

## やらないこと

- 新しい版の送信、巻き戻し、再起動、`degraded` と理由、ヘルスチェック、`minReadySeconds` と `progressDeadlineSeconds`(段階 3)。
- `job`(段階 4)、Volume(段階 5)、Route(段階 6)、Workload の鍵(段階 8)。
- DB に行が無いものの削除と、作り方の移行(段階 9)。

## リスクと注意

- `workloads` と `specs` は互いに外部キーを持つ。`specs` への外部キーは `DEFERRABLE INITIALLY DEFERRED` にし、違反がコミットのときに出ることをテストで確かめる。
- reconciler は、中身を比べるために毎回すべての Spec を読む。env と files が大きい Workload が増えると DB の負荷になる(段階 9 で見直す)。
- 段階 1 と同じく、一覧を読んだ後に行が消えると、DB に行の無い Deployment が残ることがある(段階 9 の孤児の削除で消す)。
- Docker Hub の取得回数の制限で E2E が落ちることがある。E2E で使うイメージは少なくし、名前を1か所にまとめる。
