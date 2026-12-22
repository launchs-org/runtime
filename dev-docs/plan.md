# 実装の順番と動作確認

最終更新: 2026-12-22 15:13 JST

`dev-docs/concepts.md` の設計を、どの順で作り、各段階で何を確かめるか。2026-12-19 時点の計画。

## 進め方

- 段階ごとにブランチを切る(`サービス名/機能名`。複数のサービスにまたがるときは主なサービスの名前にする)。
- 各段階で、次がすべて通ったら `main` に取り込む。
  - `task test`(単体テストと、DB を使うテスト)
  - `task e2e`(検証用の k3s での E2E テスト。前の段階の分も含めて全部)
- 実行基盤のサービス(runner、reconciler、watcher、logger、migrate)は、開発中は Docker のコンテナで動かし、検証用の k3s に管理者の kubeconfig でつなぐ(今と同じ)。k3s の中に移して RBAC を確かめるのは、最後の段階で行う。
- API を足したら、`runner/docs/openapi.yaml` と合っているかを確かめ、`runner/docs/api.http` にも足す。

## E2E テスト

- ルートに `e2e/` を置く(Go の別モジュール)。サービスではないので、`Dockerfile` と `docs/` は持たない。
- `task e2e` は、`task k3s:up` で環境を立ててから `go test ./e2e/...` を実行する。
- つなぐ先は環境変数で渡す(runner の URL、PaaS の鍵、`.k3s/kubeconfig`、検証用の DB)。
- 実クラスタに触れないよう、テストは始める前に、つなぐ先が検証用の k3s であることを確かめ、違えば止まる(kubeconfig のパスが `.k3s/kubeconfig` で、ノード名が k3s のものであること)。
- テストごとに自分の Tenant を作り、最後に消す。テストどうしがぶつからず、並べて動かせるようにするため。
- 状態が変わるのを待つときは、決まった時間だけ待つのではなく、条件を満たすまで繰り返し確かめる(上限時間つき)。
- API の応答だけでなく、必要なら Kubernetes(kubeconfig で読む)と DB も確かめる。
- Tenant の中から通信を確かめるときは、確かめる用の Workload(curl などが入ったイメージ)を `job` で動かし、終了コードで判断する。

## 段階

### 0. 土台

今の実装(runner、watcher、`deployments` テーブル、`runner/migration`)をすべて消し、新しい形の土台を作る。

作るもの:
- migrate: goose で番号付きの SQL を適用する。`cluster` テーブルにクラスタの ID を記録する。
- runner: API の骨組み(PaaS の鍵での認証、エラーの形 `{error: {code, message, details}}`、Content-Type の確認、`/healthz`)。
- reconciler(新しいサービス)と watcher: PostgreSQL のロックでのリーダーの選出、クラスタの ID の確認、DB 接続のタイムアウト(`idle_in_transaction_session_timeout` など)。
- `compose.yaml`、`compose.k3s.yaml`、`Taskfile.yml` に reconciler を足す。`task e2e` を足す。
- `e2e/` の土台(つなぐ先の確認、待つための関数)。Tenant を作って消す関数は段階 1 で足す。
- 2026-12-21 に追加: 監視(全サービスに OTel のメトリクス、トレース、ログ。ログは標準出力の JSON と OTLP)。検証用の環境に OTel Collector を置く。後の段階で足すものにも最初から入るように、土台に入れる。
- 2026-12-21 に追加: migrate が Kubernetes のバージョンを確かめ、範囲の外なら止まる。

E2E で確かめること:
- `/healthz` は鍵なしで 200。
- 鍵なし、違う鍵で API を呼ぶと 401(`unauthorized`)。
- 知らないパスは 404(`not_found`)。
- migrate が、DB に検証用のクラスタの ID を記録している。
- API を呼ぶと、OTel Collector にトレースとメトリクスが届き、runner のログに同じトレースの ID が入る。
- 本文を受け取る API がまだ無いので、JSON でない本文の 415 は controller の単体テストで確かめ、E2E は段階 1 で確かめる。

DB を使うテストで確かめること:
- migrate を2回動かしても、2回目は何もしない。
- `cluster` の ID が違うと、reconciler と watcher は何もせずに止まる。
- reconciler を2つ動かすと、リーダーは1つだけ。リーダーの接続を切ると、もう1つがリーダーになる。

### 1. Tenant

作るもの: Tenant の API、namespace、NetworkPolicy、ResourceQuota、Pod Security の印、状態(`creating` → `ready`)、削除。E2E の、Tenant を作って消す関数。塞ぐアドレスの範囲(`EGRESS_BLOCKED_CIDRS`、必須)と、検証用の環境での値(compose で Docker のネットワークの範囲を固定する)。

E2E で確かめること:
- JSON でない本文は 415(`unsupported_media_type`)、知らない項目は 400(`invalid_request`)。
- 作ると 202 で `creating`、しばらくして `ready` になる。
- namespace に `pod-security.kubernetes.io/enforce=baseline` と `launchs.org/tenant-id` が付いている。
- ResourceQuota に、指定した上限が入っている。省いた項目は既定値。
- 上限を変えると、ResourceQuota も変わる。
- 一覧と取得で同じ内容が返る。`limit` と `cursor` で区切れる。
- 削除すると `deleting` になり、namespace が消えた後で 404 になる。
- 削除中の Tenant の変更は 409(`deleting`)。

通信の制限(段階 2 で Workload が作れてから確かめる):
- 同じ Tenant の中には届く(Workload の name だけで)。
- 他の Tenant には届かない。
- Kubernetes の API サーバー、kube-system、メタデータ(`169.254.169.254`)には届かない。
- クラスタの DNS で名前を引ける。

### 2. Workload(long_running の基本)

作るもの: Workload の作成(Spec v1)、取得、一覧、台数の変更、削除。Spec の取得。Instance の一覧。Deployment、Service、版ごとの ConfigMap と Secret(作る順番は `dev-docs/rbac.md`)。イメージの digest への固定。秘密の値の暗号化。Workload の数の上限。指定できる値の上限(`MAX_*` の環境変数)。

E2E で確かめること:
- `nginx` を `count: 2` で作ると、`running` で `ready_count: 2` になる。
- タグで送ったイメージが、Spec の `image_digest` で digest になっていて、Pod もその digest で動いている。マルチアーキテクチャのイメージは、まとめた方(index)の digest になる。
- 上限を超える `count`、`cpu_millis`、`memory_mib` は 400。
- 無いイメージは 400(`image_not_found`)。
- `count: 0` で作ると `stopped` から始まる。台数を変えると増減し、0 で `stopped`。
- 同じ name は 409(`name_taken`)。削除中の name も 409。消え終わった後は作れる。
- name が DNS の制約に合わないと 400。
- env と files がコンテナに届いている(確かめる用の job で読む)。
- 秘密の値は、API の応答に無い。DB の `specs` に平文で無い。Kubernetes では Secret に入っている。
- env と files が合わせて 1MiB を超えると 400(`spec_too_large`)。
- Workload の数の上限を超えると 409(`quota_exceeded`)。
- ポートがあると `internal_address` が入り、同じ Tenant から届く。ポートが無ければ Service を作らない。
- Instance の一覧に、動いている Pod が版つきで出る。
- 削除すると、Deployment、Service、ConfigMap、Secret が消え、その後で 404 になる。

### 3. デプロイと状態の判断

作るもの: Spec の送信(新しい版)、巻き戻し、再起動、状態の判断(`progressing` / `running` / `degraded`)、`reasons`、ヘルスチェック、`deploy_timeout_seconds`、`minReadySeconds`。

E2E で確かめること:
- 中身を変えて送ると版が増え、ローリング更新の後で `observed_spec_version` が追いつき、`running` になる。
- 同じ中身を送り直すと、版が増えず、Pod も入れ替わらない(秘密の値を含む Spec でも)。
- 巻き戻すと前の版の中身で動く。版は増えない。
- 再起動すると Pod が入れ替わる。版は増えない。
- 起動してすぐ落ちるイメージは、`reasons` が付き、`deploy_timeout_seconds` の後で `degraded` になる。古い版は動き続ける。
- メモリを使い切るイメージは `OOMKilled` で、時間切れを待たずに `degraded` になる。
- 取れないイメージ(タグはあるが取得に失敗するもの)は `reasons` が付き、時間切れで `degraded`。
- readiness が通らないと `running` にならない。liveness が失敗すると再起動される。
- (動いている Instance を消し続けて `ready_count < count` が 1 分続くと `degraded` になる確認は、E2E では不安定になるので、時計を渡す単体テストで確かめる。)
- CPU やメモリの上限を超える台数にすると、`degraded`(理由は上限超過)。
- (Instance ごとに違う理由が並ぶ確認は、単体テストで確かめる。)

### 4. job

作るもの: `job` の作成、やり直し、上限時間、結果の記録、Job と Pod の片付け、停止(= 削除)。

E2E で確かめること:
- 0 で終わる job は `succeeded`、`exit_code: 0`、`finished_at` が入る。その後で Job と Pod が消える。
- 1 で終わる job は `retries` 回やり直してから `failed`。
- `timeout_seconds` を超える job は止められて `failed`。
- 無いイメージ名の形(`InvalidImageName`)は、やり直さずに `failed`。
- 実行中の job を削除すると、止まって消える。
- `job` への台数の変更、Spec の送信、巻き戻し、再起動は 409(`not_supported_for_job`)。
- 終わった job は Workload の数の上限に数えない。

### 5. Volume

作るもの: Volume の作成、容量の変更、削除。Spec の mounts。専有の Volume の決まり。

E2E で確かめること(local-path なので専有だけ):
- 作ると `ready` になる。
- マウントした Workload で書いたデータが、再起動や Spec の変更の後も残る。
- 専有の Volume を2つ目の Workload でマウントすると 409(`volume_in_use`)。
- 専有の Volume を使う Workload を `count: 2` にすると 409(`dedicated_volume_count`)。
- 専有の Volume を使う Workload の更新は、古い Pod が消えてから新しい Pod が起動する。
- マウント中の Volume の削除は 409。終わった job がマウントしていただけなら削除できる。
- 無い Volume をマウントする Spec は 409(`volume_not_found`)。
- 消した Volume を使う版への巻き戻しは 409。同じ name で作り直すと巻き戻せる。
- 容量を減らすと 400。
- Volume の容量の合計が上限を超えると 409(`quota_exceeded`)。

手で確かめること(Longhorn のある環境):
- 容量を増やすと `resizing` を経て `ready` になる(local-path は容量を増やせない)。
- 共有の Volume を複数の Workload からマウントできる。

### 6. Route

作るもの: Route の作成、付け替え、削除。`compose.k3s.yaml` で Traefik を有効にする。

E2E で確かめること(Traefik に `Host` ヘッダーを付けて送る):
- Route を作ると、その host と path で Workload に届く。path の前方一致で振り分けられる。
- 付け替えると、新しい向け先に届く。
- 向け先が `count: 0` だと 503。
- WebSocket が通る。
- 他の Tenant が使っている host は 409(`host_taken`)。同じ host と path は 409(`route_conflict`)。
- `job` に向けると 409。`http` でないポートは 400。
- Route が向いている Workload の削除は 409(`route_targets_workload`)。使っているポートを無くす Spec と巻き戻しは 409(`port_used_by_route`)。
- Tenant を削除すると、Route があっても全部消える。

### 7. ログ

作るもの: Fluent Bit(k3s に DaemonSet で置く)、logger(Fluent Bit との共有の鍵 `LOGGER_INGEST_KEY`)、`logs` テーブルとパーティションの管理、ログの API(一覧と SSE)。

E2E で確かめること:
- Workload が標準出力と標準エラーに出したものが、`stream` 付きで取れる。
- `since`、`until`、`instance`、`limit`、`cursor` で絞れる。
- `follow=true` で、後から出たログが流れてくる。切って `Last-Event-ID` で繋ぎ直すと、続きから取れる(抜けも重複も無い)。
- 終わって Pod を消した job のログが取れる。
- 削除した Workload のログが、Tenant のログの API で取れる。
- 秘密の値がログ(実行基盤のサービスのログ)に出ていない。
- 鍵なし、違う鍵で logger に送ると 401。

DB を使うテストで確かめること:
- 保存期間を過ぎた日のパーティションが捨てられ、先の日のパーティションが作られる。
- 消した Tenant のログが消える。
- 長すぎる行が切られる。

### 8. Workload の鍵

作るもの: `api_permissions`、鍵の作成と Secret、鍵での認証と権限の確認、古い版の鍵を使えなくすること、鍵ごとの呼び出し回数の制限。

E2E で確かめること(runner はまだ Docker で動いているので、コンテナから runner に届くように `LAUNCHS_API_URL` を渡す):
- `workload.scale` を持つ Workload から、対象の台数を変えられる。
- 権限に無い操作、他の Workload、他の Tenant への操作は 403。
- Workload の鍵で `api_permissions` を含む Spec を送ると 403。
- 新しい版に入れ替わった後、古い版の鍵は 401。
- 巻き戻すと、新しい鍵が作られて使える。
- Workload を削除すると、その鍵は 401。
- 短い間に何度も呼ぶと 429(`rate_limited`)で、`Retry-After` が付く。PaaS の鍵では 429 にならない。

### 9. 状態の合わせ方の残り

作るもの: DB に無いものの削除、作り方の移行(manifest のハッシュ)、二重のリーダーへの備え。reconciler と watcher の読み方を、3 秒ごとの一覧から informer(watch)に移す(段階 2b は、Workload が増えると API サーバーへの読み取りが増えるので、`shared/kube` の QPS を 100、バーストを 200 に上げて凌いでいる)。

E2E で確かめること:
- DB に行が無く、runner の印が付いたもの(手で作った Deployment など)は消える。印の無いものは消えない。
- reconciler を止めている間に作った Workload は、再開すると作られる。
- watcher を止めている間に変わった状態は、再開すると DB に入る。

DB を使うテストで確かめること:
- manifest の作り方を変えると、migrate が該当するものだけを置き換え、終わるまで待つ。失敗したものは `degraded`(作り方の移行に失敗)になり、残りは続く。
- 2つの reconciler が同時に同じものを更新すると、resourceVersion で片方が失敗し、壊れない。

### 10. クラスタの中で動かす

作るもの: `launchs-system` の manifest(ServiceAccount、ClusterRole、ClusterRoleBinding、Deployment、NetworkPolicy)。`task k3s:up` で k3s の中に実行基盤を置く。

E2E で確かめること:
- 段階 0 から 9 の E2E が、k3s の中で動かした実行基盤でも全部通る(権限が足りている)。
- `kubectl auth can-i` で、各 ServiceAccount に `dev-docs/rbac.md` の表に無い操作ができない(例: reconciler が Secret を読めない、watcher が書けない、runner が Pod 以外を読めない)。
- 利用者の Workload から、reconciler、watcher、migrate、logger に届かない。
- `api_permissions` を持つ Workload だけが runner の API に届く。

手で確かめること(gVisor のある環境):
- RuntimeClass を指定すると、利用者のコンテナが隔離したランタイムで動く。
