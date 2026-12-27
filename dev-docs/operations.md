# 運用

最終更新: 2026-12-25 17:27 JST

実行基盤を動かす人のための手順。2026-12-21 時点の設計で、まだ実装していないものを含む。

## クラスタに求めること(利用者に公開する前に確かめる)

NetworkPolicy だけでは、利用者のコンテナを閉じ込めきれない。次は、クラスタとノードの設定で満たす。

| 求めること | 満たさないと起きること | 確かめ方 |
|---|---|---|
| CNI が、Pod のプロセスが動き始める前に NetworkPolicy を効かせる | 起動直後に、API サーバー、kubelet、実行基盤の DB に接続でき、その接続は後も使える(k3s の標準構成で実測) | 起動と同時に、塞いだ先へ何度も接続する Workload を動かし、1回もつながらないこと |
| Pod からの IPv6(リンクローカルを含む)を止める | 同じノードの別の Tenant に届く(k3s の標準構成で実測) | Pod から `fe80::` の相手に接続できないこと。使わないなら、ノードの ip6tables で Pod のブリッジからの INPUT と FORWARD を捨てる |
| ブリッジを使う CNI の場合、カーネルモジュール `br_netfilter` を読み込み、`net.bridge.bridge-nf-call-iptables` と `net.bridge.bridge-nf-call-ip6tables` を 1 にする | 同じノードの Pod どうしの通信(ブリッジの中)が iptables を通らず、NetworkPolicy が効かないおそれがある | `lsmod` に `br_netfilter` があり、`sysctl net.bridge.bridge-nf-call-iptables net.bridge.bridge-nf-call-ip6tables` が 1 であること |
| ノードから内部のアドレスとメタデータへの通信を、必要なものだけにする | digest で指定されたイメージの取得で、ノードが、利用者の決めたアドレスに要求を送る | ノードのファイアウォールの設定を見る |
| RuntimeClass(gVisor など)で隔離する | カーネルの脆弱性で、コンテナからホストに抜けられる | `RUNTIME_CLASS_NAME` を設定し、起動時の警告が出ないこと |
| 終わった Pod の片付けの基準(kube-controller-manager の `terminated-pod-gc-threshold`、既定 12500)を下げる(例: 500) | 追い出しを繰り返す Workload の、終わった Pod の記録が溜まり、クラスタ全体の読み書きが重くなる | kube-controller-manager の引数を見る |
| 非公開のイメージ(`image_pull_auth`)を使うなら、Kubernetes 1.35 以降にする(`KubeletEnsureSecretPulledImages` を切らない) | ノードに残った他の Tenant の非公開イメージを、名前と digest を知っていれば鍵なしで使える | クラスタの版と kubelet の設定を見る |
| kubelet の `podPidsLimit` を設定する | 1つのコンテナが、ノードのプロセスの数を使い切る | kubelet の設定を見る |

## rootless_build を使うためのノードの準備

`deploy/base/node-setup` の DaemonSet を入れる(`kubectl apply -k deploy/base/node-setup`)。特権の Pod が各ノードで次の 2 つをする。

- `/var/lib/kubelet/seccomp/launchs/rootless-build.json` を置く。
- `user.max_user_namespaces` が 11255 より小さければ、11255 にする(Talos の既定は 0)。

特権の DaemonSet を置きたくない場合は、同じ 2 つをノードの設定で行う。準備が無いと、`rootless_build` の job だけが動かない。コンテナが作られないまま(`CreateContainerError`、`cannot load seccomp profile`)、`timeout_seconds` を超えてから `failed` になる。
DaemonSet を消しても、ノードのファイルと値は残る。

Ubuntu 23.10 以降のノードは、AppArmor が user namespace を制限するので、DaemonSet だけでは `rootless_build` の job が失敗する(`unshare` が断られる)。
ノードの設定で `kernel.apparmor_restrict_unprivileged_userns=0` にする。ノード全体の制限を外すことになるので、DaemonSet では自動で変えない。

## 使用量が出ないとき

watcher のログに「仕事に失敗しました」(`step=usage`)が出る。

- 証明書のエラー: kubelet の証明書が、クラスタの CA で署名されていない。Talos では、`rotate-server-certificates` を有効にして証明書を承認するか、CA を `KUBELET_CA_FILE` で渡す。検証用のクラスタだけ、`KUBELET_INSECURE_TLS=true` でもよい。確かめないと、ノードになりすましたものに watcher の認証情報が渡りうる。
- 403: `nodes/stats` の get が無い(`dev-docs/rbac.md`)。
- つながらない: watcher の Pod からノードの 10250 番に届くことを、ノードのファイアウォールで確かめる。

## Kubernetes のバージョンを上げる

実行基盤は、バージョンごとに動かせる Kubernetes の範囲を持つ。migrate は起動時に確かめ、範囲の外なら失敗する(`dev-docs/concepts.md` の「Kubernetes のバージョン」)。

1. 上げた後の Kubernetes のバージョンが、今の実行基盤の範囲に入っているかを確かめる。
2. 入っていなければ、先に、そのバージョンに対応した実行基盤に上げる(migrate が先に動き、その後で runner、reconciler、watcher、logger が入れ替わる)。
3. Kubernetes を上げる。
4. migrate をもう一度動かし、範囲の中であることを確かめる。

## 実行基盤を新しい版に上げる

1. runner、reconciler、watcher を止める(利用者の Workload は動き続ける)。
2. migrate を動かし、成功を待つ。
3. reconciler のイメージの `migrate-manifests` を、reconciler と同じ環境変数で動かし、成功を待つ。作り方の変わった Workload を、`MANIFEST_MIGRATION_PARALLEL` 個ずつ置き換える。
   - 「別の台がリーダーとして動いています」で失敗したら、古い reconciler が残っている。止めてからやり直す。
   - 途中で止めても、もう一度動かせば続きから行う。
   - 終わらなかった Workload は `degraded`(`migration_failed`)になり、ログに `workload_id` が出る。その後、watcher が実際の様子から状態を判断し直すので、ログを見て対応する。
4. runner、reconciler、watcher、logger を起動する。

クラスタの中では、台数を 0 にする → Job `migrate` と `migrate-manifests` を、前のものを消してから順に適用し、それぞれ成功を待つ → `services` を適用する。見本は `deploy/k3s/apply.sh`。

## 秘密の値を `secret: false` で送ってしまったとき

PaaS が秘密の値を `secret: false`(か省略)で送ると、その版は、値を ConfigMap と DB に平文で持ち、`GET /workloads/{id}/specs/{version}` でも読めてしまう。直し方:

1. 値を `secret: true` にした Spec を、デプロイする(新しい版ができる)。
2. 間違えた版を、巻き戻しの先にしない。古い版を消す API は無い。新しい方から `SPEC_HISTORY_LIMIT` 個に入らなくなれば自動で消えるが、急ぐなら、DB から手で消す(`specs` の行。今の版は消さない)。
3. 漏れたとみなして、その値(パスワードや鍵)を作り直す。
4. DB から手で消した版の ConfigMap は、自動では消えない(名前が分からなくなるため)。`kubectl delete configmap` で、その版のものを消す。

## ほかの仕組みが Pod に差し込むもの

Datadog やサービスメッシュのように、admission webhook で Pod に中身を差し込むものがあるクラスタでは、launchs と Tenant の namespace を対象から外す。差し込まれた `hostPath` などが Pod Security の `baseline` に断られて、Pod が1つも作られない。利用者のコンテナに、頼まれていないものを入れないためでもある。例は `deploy/talos/infra/no-injection.yaml`。
Longhorn の namespace も外すとよい。共有の Volume のために Longhorn が作る Pod にも差し込まれ、最初のマウントに 5 分以上かかった(2026-12-23 に実測)。

## DB の接続の数

1 台が使う接続の上限は、runner 40、logger 12、reconciler と watcher が 10 ずつ。`deploy/base` の台数(2 台ずつ)では合わせて 144 で、入れ替えの途中は 1 台ずつ増えて 216 になる。PostgreSQL の `max_connections` の既定(100)では足りないので、250 以上にする。台数を増やすときは、計算し直す。

## DB のバックアップ

- 実行基盤の外(運用)で取る。DB が常に正なので、古いバックアップから戻すと、その後に作ったものはクラスタから消える(`dev-docs/concepts.md` の「前提」)。

## ログ

- logger と Fluent Bit の間の鍵(`LOGGER_INGEST_KEY`)は、両方に同じ値を渡す。**食い違うと、logger は 401 を返し、Fluent Bit は 4xx を送り直さずに捨てるので、ログが黙って失われる**(logger には、断った数の警告が 1 分に 1 回出る)。
- 鍵を入れ替える順番は、**Fluent Bit を止める → logger を新しい鍵で起動する → Fluent Bit を新しい鍵で起動する**。止めている間のログは、ノードのファイルに残り、起動後に読む(logger を先に入れ替えると、古い鍵の Fluent Bit が送る間、ログが捨てられる)。入れ替えた後に、`launchs.logger.lines.received` が増えていることを確かめる。
- logger に書けない間(5xx、通信の失敗)は、Fluent Bit が各ノードのディスクに溜めて(上限 256MB)送り直す。上限を超えると古いものから捨てる。上限(256MB)は、ノードの全コンテナの合計で、ラベルなども一緒に溜めるので、元のログの量では 70〜80MB ほど。ログを大量に出す Workload が 1 つあると、同じノードの他の Tenant の分も押し出される。
- アクセスログは、Ingress コントローラーが Traefik のときだけ集まる。Traefik に `--accesslog=true`、`--accesslog.format=json`、`--accesslog.fields.queryparameters.defaultmode=drop`、`--accesslog.fields.headers.defaultmode=drop` を付け(例: `deploy/talos/infra/traefik.yaml`)、そのログのファイルの場所を、Fluent Bit の環境変数 `ACCESS_LOG_PATH` で渡す。Traefik 3.7 で確かめた。
- 接続元の IP は、Traefik に直接つないできた相手になる。前に中継(cloudflared など)を置くときは、Traefik の `--entryPoints.web.forwardedHeaders.trustedIPs` と、logger の `ACCESS_LOG_PROXY_CIDRS` の両方に、**中継の範囲だけ**を入れる。利用者のコンテナが Traefik に直接届く範囲を入れると、接続元を偽れる。
- ログの量に Tenant ごとの上限は無い。ログの多い Workload があると、DB とディスクを使い切り、実行基盤の全体に影響する。**DB の大きさと `logs` のパーティションの大きさを見張る**。足りなくなりそうなら、`LOG_RETENTION_DAYS` を減らす(次の片付けで古い日が捨てられる)。
- `pg_dump` は、実行している間、`logs` の親の表にロックを持つので、その間はパーティションの作成と削除ができない(logger は短い待ちで諦め、次の回に回す。受け取りは、パーティションがある日の分なら止まらない)。`pg_dump` が長く続くと、追尾も遅れる(下)。
- 各ノードで、inotify の `max_user_instances` が小さい(既定 128)と、多数の Pod が動くノードで Fluent Bit がファイルを監視できず、ログを集められなくなる。足りなければ `fs.inotify.max_user_instances` を増やす(例: 512)。
- `pg_dump` などで、`logs` を論理バックアップから戻すと、`xid` が巻き戻り、前の `Last-Event-ID` では続きを取れない。ログの表は戻さないことを勧める。
- 長く続くトランザクション(手での操作、`pg_dump` など)がある間は、ログの追尾が遅れる(取りこぼしはしない)。
- 受け取りの logger を複数台で動かすときは、すべての台に同じ `LOGGER_INGEST_KEY` を渡す。片付け(パーティションの作成と削除、消した Tenant のログの削除)はリーダーの1台だけが行う。
- 同じ日のパーティションの作成と削除は、親の表のロックを短く取る。取れなければ、作成は受け取りが 503 を返して Fluent Bit が送り直し、削除は次の回に回る。

## 監視

- 各サービスは OTLP でメトリクス、トレース、ログを送る。送り先は `OTEL_EXPORTER_OTLP_ENDPOINT` などの環境変数で決める。Datadog に送るときは、Datadog Agent の OTLP の受け口に向ける。
  - 送り方は HTTP(`http/protobuf`、受け口は 4318)だけ。`OTEL_EXPORTER_OTLP_PROTOCOL=grpc` は使えない(指定しても HTTP で送るので、gRPC の受け口(4317)に向けると、何も届かずに起動だけ成功する)。
  - 送る内容には、ログの本文、エラーの文、Kubernetes の接続先、SQL の文(値は除く)が含まれる。送り先は同じノードの Agent(`localhost`)か `https://` にする。`OTEL_EXPORTER_OTLP_HEADERS` に API キーを入れるときは、必ず `https://` にする(`http://` だと、キーも平文で流れる)。
  - 複数台の reconciler と watcher は、台ごとに `service.instance.id` が付く。リーダーの gauge(`launchs.leader.active`)は、台ごとに見て、台の合計が 1 であることをアラートにする。
- アラートは運用で用意する。少なくとも次を見る。
  - reconciler と watcher のリーダーが、それぞれちょうど1台いること
  - reconcile の失敗が続いていないこと
  - `degraded` の Workload の数
  - logger の書き込みの失敗と遅れ
