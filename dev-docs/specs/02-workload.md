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
| 暗号文と置き場所の結び付け | AES-GCM の追加の認証データに、Workload の ID、版、種類(env か file)、名前(か path)を入れる。DB に書ける相手が、別の Tenant の暗号文を自分の Spec に写しても、復号できないようにするため |
| 暗号化のコードの置き場所 | `shared/secret`。runner(暗号化。段階 3 では復号も)と reconciler(復号)の両方が使うため |
| レジストリへの問い合わせ | `runner/src/registry`(新しいパッケージ。service は interface で受け取る)。`github.com/google/go-containerregistry` を使う(トークンの取得、省略形の補完、マルチアーキテクチャの index の digest を任せられる)。認証なし、上限時間は 10 秒 |
| レジストリの答えの分け方 | 404 と 401 と 403 は `image_not_found`(400)。Docker Hub は、無いイメージに 401 を返すため。429、5xx、時間切れ、接続の失敗は `registry_unavailable`(502)。イメージの書き方が不正なら `invalid_request`(400、`spec.image`) |
| `image_digest` の形 | `docker.io/library/nginx@sha256:...` のように、レジストリ名から書く。タグと digest の両方が書かれていれば digest を使う。digest で指定されていれば問い合わせない。組み立てた結果は `github.com/distribution/reference` でも確かめ、コンテナランタイムが読めない書き方は 400(`spec.image`) |
| レジストリの接続先の制限(SSRF) | イメージの名前は利用者が決めるので、runner から内部のアドレスへ要求を出させられないようにする。名前を解決した後の、実際に接続する IP を見て、グローバルでないもの(ループバック、私設、リンクローカル、CGNAT、マルチキャスト、未指定など。IPv4 を埋め込んだ IPv6 も)を断る。IPv6 は、公開の範囲(`2000::/3`)だけを許し、その中の特別な範囲を除く。リダイレクトとトークンの取得先にも効く。プロキシの環境変数は使わない。自前のレジストリのために、許す範囲を環境変数 `REGISTRY_ALLOWED_CIDRS`(カンマ区切り、既定は空)で足せる。断ったときは `registry_unavailable` |
| レジストリの失敗のログ | HTTP の番号と失敗の種類だけを出す。応答の本文は、相手が自由に書けるので、エラーの文に入れない |
| メモリの下限 | `memory_mib` は 16 以上。4 以下ではコンテナが起動できない(実測) |
| 上限が既定値より小さいとき | `MAX_*` を既定値(CPU 250 など)より小さくしたら、省いた項目には上限の値を入れる。省くだけで上限を超えられないようにするため |
| `count` の必須 | `long_running` で省くと 400。上限は `MAX_COUNT` |
| Workload の数の上限 | DB の行を数える(削除中も、消え終わるまで数える)。Tenant の行を `FOR UPDATE` でロックして数える |
| Tenant が削除中のとき | 中の Workload の作成と変更は 409(`deleting`)。取得すると `status` は `deleting`。Workload の削除は 202。Tenant が `creating` の間は作成できる(反映は reconciler が Tenant の用意を待つ) |
| Workload の一覧 | Tenant が無ければ 404。並びと cursor は Tenant の一覧と同じ(`created_at`、`id`) |
| Spec の一覧 | `GET /workloads/{id}/specs` も作る(版の新しい順。cursor は版)。1つの版が 1MiB を超えることがあるので、`limit` は 1〜20、既定 10 にする。段階 2 では v1 だけが返る |
| ポート | name は Workload の name と同じ決まり。name の重複は 400。番号と L4 のプロトコル(`http` と `tcp` は同じ TCP)の組の重複も 400。50 個まで。Kubernetes のコンテナのポート名は 15 文字までなので、コンテナ側には名前を付けず、Service のポートにだけ名前を付け、`targetPort` は番号にする |
| env の name | Kubernetes の従来の決まり(英字、数字、`-`、`_`、`.`。数字で始まらない。1〜253 文字)。重複は 400。`LAUNCHS_` で始まる名前は、実行基盤が使うので 400(段階 8 の `LAUNCHS_API_TOKEN` などを上書きされないようにするため)。`.` と、`..` で始まる名前も 400。1000 個まで。`value` は必須で、省略と null は 400(空文字は通る)。files の `content` も同じ。応答は秘密の値を省くので、PaaS がそれを送り返したときに、黙って空の値に変わらないようにするため |
| env の1つの大きさ | `名前=値` が 131071 バイトまで。Linux が、環境変数1つをそれより大きく渡せず、コンテナが起動しないため。大きい値は files を使う |
| files の path | 絶対パスで、`path.Clean` した形と同じもの(`..`、`//`、末尾の `/` は 400)。`/` そのもの、`:` を含むもの、`/proc` と `/sys` と `/dev` の下は 400。重複と、片方がもう片方の親になる組(`/a` と `/a/b`)も 400。全体で 1024 バイトまで(コンテナランタイムが前に付ける path と合わせて 4096 を超えると起動しないため。4000 で失敗することを確かめた)、`/` で区切った1つは 255 バイトまで(Linux の上限)、100 個まで |
| 文字列の NUL | command、args、env、files、image のどこでも 400。PostgreSQL の `jsonb` に入らず、環境変数にも入れられないため |
| 1MiB の数え方 | env の value と files の content の、UTF-8 のバイト数の合計(秘密の値は暗号化する前)。ちょうど 1MiB は通る。超えたら 400(`spec_too_large`)。command と args は合わせて 64KiB まで、かつ合わせて 1000 個まで(`invalid_request`。空の文字列を大量に並べられないようにするため)。JSON にすると膨らむ文字(改行など)が多いと、1MiB の前に本文の上限(2MiB)に当たって `invalid_request` になる |
| 誤りの一覧の長さ | `details` は 100 件まで。それより多ければ切る(小さな要求で巨大な応答を作らせないため) |
| `$(NAME)` の展開 | command と args の `$` は、Kubernetes が env の値に置き換えないよう、`$$` にして渡す。Kubernetes の書き方を API に漏らさず、送られた文字列をそのままコンテナに渡すため |
| 秘密の値の応答 | `secret: true` と name(か path)だけを返す。`value`、`content` の項目そのものを入れない |
| Instance の `state` | Pod が消えている途中か、`phase` が Succeeded なら `terminated`。`phase` が Failed なら `failed`。コンテナが動いていて準備できていれば `running`。待ちの理由が `CrashLoopBackOff`、`ImagePullBackOff`、`ErrImagePull`、`InvalidImageName`、`CreateContainerConfigError`、`CreateContainerError`、`RunContainerError` なら `failed`。それ以外は `starting`。`last_error` は、失敗とみなす待ちの理由(上の一覧。`ContainerCreating` などの正常な待ちは入れない)と、一番新しい終了の理由と終了コード。Kubernetes が返す自由文(`message`)は、環境の情報が混ざることがあるので入れない |
| Kubernetes に届かないときの Instance の一覧 | 503(`cluster_unavailable`)。問い合わせの上限時間は 5 秒 |
| Kubernetes のものの名前 | Deployment と Service は Workload の name。版ごとの ConfigMap と Secret は `<name>-v<版>-<持ち主の Deployment の UID の先頭 8 文字>`。UID を入れるのは、Deployment が手で消されて作り直されたときや、同じ name で別の Workload を作ったときに、残っている古いものを「作ってある」と取り違えないため(読む権限が無いので、中身では見分けられない)。中身が無ければ作らない。キーは `env-<番号>`、`file-<番号>`(env の name と path には、ConfigMap のキーに使えない文字があるため) |
| 作っている途中の印 | 初めて作る Deployment は `replicas: 0` で、`launchs.org/manifest-hash` を付けない。ConfigMap と Secret を作ってから、あるべき manifest(ハッシュ付き)に置き換える。途中で落ちても、次の回はハッシュが無いので続きから行う |
| 反映の差の見つけ方 | 注釈のハッシュに加えて、こちらが決めた項目が、実際の Deployment と Service でもその値かを比べる(`equality.Semantic.DeepDerivative`。Kubernetes が足した項目は無視される)。`replicas`、イメージ、env などを手で変えられても戻す。`paused` と Service の `type`、`ownerReferences` も見る |
| 置き換え方 | Deployment は、変えられない `selector` を除いて、`spec` を丸ごと置き換える。項目を選んで写すと、後の段階で足した項目が黙って抜けるため |
| 置き換える直前の読み直し | してよいが、判断に使ったものと UID と `metadata.generation` が同じことを確かめ、違えば失敗にして次の回に任せる。確かめないと、二重のリーダーのとき、古い判断で新しい内容を上書きできてしまうため |
| ConfigMap と Secret が消されたとき | 使える台数が `count` に足りない間は、差が無くても毎回作り直しを試す(`AlreadyExists` は続ける)。読む権限が無くても、参照先が無いまま止まり続けないようにするため。中身が変わっていない回は、これに失敗しても(復号できないなど)、Service と Deployment の反映は続け、失敗は最後に返す。台数を減らすことや止めることが、鍵の問題でできなくならないように |
| 復号する時 | ConfigMap と Secret を実際に作る直前だけ。差が無い回と、削除では復号しない(`concepts.md` の「秘密の値」) |
| Tenant の用意ができていないとき | reconciler は、Tenant の `status` が `ready` の間だけ、中の Workload を反映する。通信の制限と上限が無いまま Pod を動かさないため |
| 持ち主の違うもの | 自分のものとは、`app.kubernetes.io/managed-by` と `launchs.org/workload-id` の両方が合うもの。判定は `shared/model` の1つの関数で行う。同じ名前の違うものがあれば、reconciler も watcher も触らずに失敗を返し、行も消さない(動いているものを、DB から見えなくしないため。人が片付ける) |
| 行を消す条件 | Deployment が無く、終わっていない Pod も残っていないこと |
| Pod の数え方 | `phase` が `Failed` と `Succeeded` の Pod は数えない。一時的なディスクの超過で追い出された Pod の記録は、台数を減らしても残るので、数えると `stopped` にならないため |
| 1つの Tenant の Pod の数 | ResourceQuota の `pods` で上限を付ける(reconciler の環境変数 `MAX_PODS_PER_TENANT`、既定 50。ノードの枠より十分小さくする。既定の `quota` で、既定の大きさの Pod は CPU の上限で 8 個までなので、普段は当たらない。1つの Workload を 50 台より多く動かす Tenant があるなら、ノードの数に合わせて上げる)。小さな Pod を大量に作って、ノードの Pod の枠(既定 110)と IP を使い切れるため。API の `quota` には出さない |
| Kubernetes を呼ぶ速さ | client-go の既定(1 秒 5 回)では、Workload 50 個で1周に 10 秒かかる(実測)。`shared/kube` で 1 秒 100 回、一度に 200 回までにする。informer への移行は段階 9 |
| Pod の安全の設定 | `automountServiceAccountToken: false`、`enableServiceLinks: false`(他の Workload の情報が env に混ざらないように)、`seccompProfile: RuntimeDefault`、`capabilities.drop: [NET_RAW]`(同じノードの他の Tenant に、偽の ARP などでなりすませないように)。RuntimeClass は環境変数 `RUNTIME_CLASS_NAME`(reconciler。空なら付けず、起動時に警告を出す) |
| watcher の判断(段階 2) | `count` が 0 で Pod が残っていなければ `stopped`。全台が今の版で使える状態なら `running` にして `observed_spec_version` を今の版にする。それ以外は `progressing`。`reasons` は空の配列。`degraded` と理由は段階 3 |
| 変更の直後の `status` | runner は、あるべき状態(台数。段階 3 からは版と再起動も)を変えるたびに `generation` を 1 増やし、watcher は、判断に使った行の `generation` を `observed_generation` に、`status` と一緒に書く。2つが違う間は、API は `progressing` を返す(`reasons` は空)。変えた直後に古い `running` が返ると、PaaS が反映の前に成功とみなすため。同じ台数への変更は、何も変わらないので増やさない |
| `count` を変えたとき | 台数がそろうまで `progressing`、そろうと `running`(0 なら `stopped`)。`observed_spec_version` は変わらない |
| `count: 0` の版 | `stopped` になったときも `observed_spec_version` を今の版にする(古い版の Instance がもう無いので、反映は終わっている) |
| Tenant が `ready` でない間の Workload の削除 | 削除は `ready` を待たずに行う(Tenant 自身が削除中なら、namespace ごと消えるので何もしない) |
| E2E で中身を確かめる方法 | `job` は段階 4 なので、env と files を標準出力に出す `long_running` の Workload を動かし、検証用の kubeconfig で Pod のログを読む |

## 作るもの

### 2a: runner と DB

| 層 | ファイル | 中身 |
|---|---|---|
| migrate | `migrate/migration` の 00003_workloads.sql | `workloads`、`specs`(`dev-docs/database.md` の表のとおり。CHECK、`(id, spec_version)` の遅延する外部キー、`(tenant_id, created_at, id)` のインデックス)。`spec_mounts` は段階 5、`workload_api_keys` は段階 8 |
| shared model | `shared/model` の workload.go ほか | `WorkloadID`、`WorkloadType`、状態の値、ラベル(`launchs.org/workload-id`、`launchs.org/spec-version`) |
| shared | `shared/secret` | AES-GCM の暗号化と復号、鍵の読み込みと鍵の ID |
| runner model | `runner/src/workload/model` の workload.go、spec.go、env.go、file.go、port.go、resources.go、name.go、limits.go、instance.go ほか | 値の型と検証、状態の導出、`internal_address`、台数の変更、削除の受け付け |
| runner service | `runner/src/workload/service` の workload.go ほか | 作成、一覧、取得、台数の変更、削除、Spec の取得と一覧、Instance の一覧 |
| runner registry | `runner/src/registry` | digest への固定 |
| runner repository | `runner/src/workload/repository` の workload.go、spec.go ほか | `workloads` と `specs`(runner の列だけ)。秘密の値の暗号化は service で済ませ、repository は暗号文だけを扱う |
| runner cluster | `runner/src/workload/cluster` の instance.go | Pod の一覧から `Instance` を作る |
| runner controller | `runner/src/workload/controller` の workload.go、spec.go、instance.go ほか | API と、エラーの `code` への対応 |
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

- [x] (単体)Workload と Spec の値の決まりが、上の「決めること」と `openapi.yaml` のとおり
- [x] (単体)タグが digest に固定される。index は index の digest になる。無いイメージは `image_not_found`、問い合わせの失敗は `registry_unavailable`
- [x] (単体)秘密の値が、API の応答、ログ、エラーの文に出ない
- [x] (DB)`specs` に秘密の値が平文で入らない
- [x] (DB)同じ name は 409、数の上限は同時に作っても守られる、Tenant を消すと中の行も消える
- [x] (単体)runner から内部のアドレスへ、イメージの名前、リダイレクト、DNS のどれを使っても接続できない
- [x] (DB)runner は watcher の列を書かない
- [x] (DB)台数の変更と削除が同時でも、受け付けた削除が消えない
- [x] `task check` と `task e2e`(前の段階の分)が通る

### 2b

- [x] (E2E)`nginx` を `count: 2` で作ると `running`、`ready_count: 2`、`observed_spec_version: 1` になる
- [x] (E2E)Pod のイメージが `image_digest` と同じ digest で、index の digest である
- [x] (E2E)上限を超える値、無いイメージ、不正な name は 400
- [x] (E2E)`count: 0` は `stopped` から始まる。台数を変えると増減し、0 で `stopped` に戻る
- [x] (E2E)同じ name と、削除中の name は 409(`name_taken`)。消え終わった後は作れる
- [x] (E2E)env と files が、秘密の値も含めてコンテナに届く。`$(NAME)` を含む args がそのまま届く
- [x] (E2E)秘密の値が、API の応答と DB の平文に無く、Kubernetes では Secret に入っている
- [x] (E2E)1MiB を超えると 400(`spec_too_large`)、数の上限を超えると 409(`quota_exceeded`)
- [x] (E2E)ポートがあると `internal_address` が入り、同じ Tenant から name だけで届く。ポートが無ければ Service が無い
- [x] (E2E)Instance の一覧に、動いている Pod が版つきで出る
- [x] (E2E)削除すると Deployment、Service、ConfigMap、Secret が消え、その後で 404 になる
- [x] (E2E)他の Tenant、kube-system、API サーバーに届かない。クラスタの DNS で名前を引ける。インターネットには届く(制限の無い namespace の Pod を対照にして、制限のせいで届かないことも確かめた。IPv6 のリンクローカルも別 Tenant に届かない)。メタデータ(`169.254.169.254`)は、検証用のクラスタに応答する相手が無いので E2E では確かめられない(塞ぐ範囲に常に入ることは manifest のテストで確かめる)
- [x] `task check` と `task e2e` が通る(`task e2e` は 4 回続けて通った。最後の1回前に、Scale の E2E の不安定さを直した)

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
| 作る順番(`replicas: 0` → ConfigMap と Secret → Service → 置き換え。Pod が動く前に Service があるように)。途中で失敗した後の次の回で続きができる。`AlreadyExists` は続ける。Conflict は上書きしない | `rbac.md` の「作る順番」 | 単体(偽の clientset) |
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

- **k3s の標準構成の NetworkPolicy には穴がある(2026-12-22 に実測)。利用者に公開する前に、CNI を決める必要がある。**
  - Pod の起動から約 1 秒の間、塞いだはずの先(API サーバー、kubelet、実行基盤の PostgreSQL と runner)に接続できる。その間に張った接続は、制限が効いた後も使える。別の Tenant の Pod には、この間も届かなかった。
  - IPv4 だけのクラスタでは IPv6 に規則が入らず、リンクローカル(`fe80::`)で、同じノードの別の Tenant の Pod に届く。検証用の k3s では、`task k3s:up` がノードの ip6tables で塞ぐ。
  - 実行基盤のコードでは直せない。`dev-docs/concepts.md` の「前提」と `dev-docs/operations.md` に、CNI とノードに求めることを書いた。
- digest で指定されたイメージは、runner が問い合わせないので、ノードのコンテナランタイムが、書かれたレジストリに直接取りに行く。ノードから内部のアドレスへの通信は、ノードのファイアウォールで塞ぐ(`dev-docs/operations.md`)。

- `workloads` と `specs` は互いに外部キーを持つ。`specs` への外部キーは `DEFERRABLE INITIALLY DEFERRED` にし、違反がコミットのときに出ることをテストで確かめる。
- reconciler は、中身を比べるために毎回すべての Spec を読む。env と files が大きい Workload が増えると DB の負荷になる(段階 9 で見直す)。
- 段階 1 と同じく、一覧を読んだ後に行が消えると、DB に行の無い Deployment が残ることがある(段階 9 の孤児の削除で消す)。
- Docker Hub の取得回数の制限で E2E が落ちることがある。E2E で使うイメージは少なくし、名前を1か所にまとめる。
- `runner/src/registry` は新しい層だが、`.golangci.yml` の層の規則と `tools/checks` にはまだ入っていない。決まりの変更は利用者に聞いてからにする。それまではレビューで見る。
- JSON の重複したキーと、大文字小文字だけが違うキーは、Go の標準の読み方(後に書いたものが勝つ)のまま。呼ぶのは信頼する PaaS だけなので受け入れる。
- `Docker-Content-Digest` を返さないレジストリのイメージは、タグでは指定できない(502)。digest で指定すれば使える。
