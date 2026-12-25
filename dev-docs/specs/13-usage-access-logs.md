# 段階 13: 使用量とアクセスログ

- 状態: 承認済み(2026-12-25)
- ブランチ: `watcher/usage`(13a: 使用量)、`logger/access-logs`(13b: アクセスログ)
- 元の計画: `concepts.md` の「後で考えること」(使用量)と「Route」(アクセスログ)

## 目的

PaaS の画面で、Workload ごとの CPU とメモリの使用量と、Route ごとのアクセスログを見られるようにする。取り方は抽象化し、Kubernetes 以外の実行環境でも、取る所だけを差し替えれば済む形にする。

## 決めること

| 問い | 決めたこと |
|---|---|
| 使用量をどこから取るか | 各ノードの kubelet の `/stats/summary` を、watcher が読む(2026-12-25 に利用者が決定)。metrics-server を入れなくてよく、通信量も取れる |
| 使用量の抽象化 | watcher の service は、使う側の interface `UsageSource`(「今の Instance ごとの使用量を返す」だけ)を通す。渡る値は `UsageSample`(Workload の ID、Instance の名前、時刻、CPU の累計、メモリ、通信量の累計)で、kubelet、ノード、Pod の言葉を含まない。kubelet を知っているのは `usage/cluster` だけ |
| kubelet への道 | API サーバーの中継(`nodes/proxy`)は使わず、ノードの 10250 番に直接つなぐ。`nodes/proxy` の権限は、どのコンテナの中でもコマンドを実行できる強さがあるため。足す権限は `nodes/stats` の get だけ(ノードの住所は Pod の情報から分かるので、`nodes` は読まない) |
| kubelet の証明書 | 既定は、クラスタの CA で確かめる。自己署名のクラスタ(Talos の既定など)では確かめられないので、環境変数 `KUBELET_CA_FILE` で CA を渡すか、`KUBELET_INSECURE_TLS=true` を明示する。確かめない設定では、ノードになりすましたものに watcher のトークンが渡る危険があるので、検証用のクラスタだけにする |
| 取る間隔 | 5 秒おきに見て、kubelet の時刻が前と変わった Instance だけを書く(環境変数 `USAGE_INTERVAL`。2026-12-25 に利用者の指摘で 30 秒から変更)。kubelet の値が変わるのは、検証用の k3s で測ると 10 〜 20 秒ごとなので、これより細かく見ても増えない。1 秒ごとの値が要るようになったら、`UsageSource` の作りを、各ノードの収集役に替える。リーダーの watcher だけが取る。1 つのノードが応えなくても、ほかのノードの分は書き、応えないノードを待つのは 5 秒まで |
| CPU の計算 | 累計(`usageCoreNanoSeconds`)の差を、時間の差で割る。瞬間の値だと、間の山を見逃すため。累計が減ったら(作り直し)、その回は書かない |
| メモリの値 | `workingSetBytes`。上限を超えて落とされるときに比べられる値と同じため |
| 保存 | 新しい表 `usage_samples`(Workload、Instance、時刻、CPU、メモリ、受信、送信)。書くのは watcher だけ。日ごとのパーティションにはせず(残すのは 1 日分で、Workload と一緒に消すため)、そのままの値は 24 時間残す。1 分ごとの平均と最大にまとめた `usage_minutes` を 7 日(`USAGE_RETENTION_DAYS`)残す |
| 使用量の API | `GET /api/v1/workloads/{id}/usage?since=&until=&step=`。`step` ごとの平均と最大を、Instance の合計で返す。割り当て(Spec の CPU とメモリ)も返す。CPU は確保した量で上限ではないので、使用量が超えることがある。点は 1 回 500 個まで |
| アクセスログをどこから取るか | kubelet からは取れない(HTTP の要求を見ていない)。入口の Traefik が JSON で出し、今ある Fluent Bit → logger の道で集める。watcher は関わらない |
| Traefik での出し方 | 標準のアクセスログを使い、v2 のような自作のプラグインは作らない(2026-12-25 に利用者が決定)。プラグインは全部の通信が通る所で動き、不具合が全サイトに及ぶため。件数や応答時間の集計は、保存した行から作る |
| 本当の接続元の IP | Cloudflare の後ろでは、つないでくるのは cloudflared なので、Traefik の `forwardedHeaders.trustedIPs` で cloudflared の範囲だけを信用する。信用しない所から来た `X-Forwarded-For` は使わない。利用者が前に足した偽の値を拾わないよう、信用できる最後の値を使う。最初に本物の Traefik で確かめ、だめなら、IP を整える所だけ v2 のプラグイン(`launchs-edge`)を使う。確かめた結果(2026-12-25、Traefik 3.7.17): 信用しない所からの `X-Forwarded-For` は無視され、`ClientHost` は直接つないできた相手になる。信用する所からなら `ClientHost` にヘッダーの並び全体(`6.6.6.6, 203.0.113.9`)が入るので、logger が、後ろから見て、自分たちの中継(`ACCESS_LOG_PROXY_CIDRS`)でない最初の 1 つを取る。標準の設定で足りるので、プラグインは要らない |
| アクセスログの抽象化 | logger の受け口 `POST /ingest/access` は、共通の形(Route の ID、時刻、メソッド、パス、番号、応答時間、大きさ、接続元)だけを受ける。Traefik の項目名から直すのは Fluent Bit の設定の中だけ。入口を別のものに替えても、logger から後ろは変えない |
| どの Route のものか | JSON の `KubernetesIngressName`(`r-<Route の ID>`)と `KubernetesIngressNamespace` から決める(Traefik 3.7.17 で確かめた。`RouterName` はホスト名がつながっていて、切り分けにくい)。logger は、DB に無い Route の行と、どの Route にも当たらなかった行を捨てる |
| 残さないもの | クエリ文字列(`?` の後ろ)、ヘッダー、Cookie。URL にトークンやパスワードが入ることがあるため。v2 はクエリも残していた。Traefik の `accesslog.fields.queryparameters.defaultmode=drop` で、出す前に落とす(確かめた)。logger でも `?` から後ろを切る |
| 接続元の IP | 残す(v2 と同じ)。環境変数 `ACCESS_LOG_CLIENT_IP=false` で残さなくできる |
| 保存の期間と量 | 新しい表 `access_logs`(日ごとのパーティション)。書くのは logger だけ。期間は 7 日(`ACCESS_LOG_RETENTION_DAYS`)。1 つの Route が 1 分に 6000 行を超えたら、超えた分は捨て、捨てた数はメトリクスに出す |
| アクセスログの API | `GET /api/v1/routes/{id}/access-logs`。新しい順。`since`、`until`、`status`(2xx など)、`path`(前方一致)、`limit`、`cursor` |
| Workload の鍵 | どちらの API も、Workload の鍵では使えない(既定の拒否のまま) |

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `usage_samples`、`access_logs` |
| watcher(13a) | `usage/` の service(計算、間隔、片付け)、repository、`usage/cluster`(kubelet を読む `UsageSource`) |
| logger(13b) | `POST /ingest/access`、保存、片付け(ログの日ごとの表の仕組みを共用する) |
| runner | 2 つの API |
| deploy | `rbac.yaml`(watcher)、ネットワークの許可(watcher からノードの 10250 番)、Traefik のアクセスログの設定(k3s と Talos の launchs 用だけ)、Fluent Bit の入力 |
| E2E | `TestRBAC_ExactlyTheTable` の表 |
| 文書 | `concepts.md`、`architecture.md`、`database.md`、`rbac.md`、`operations.md`、`openapi.yaml`、`api.http` |

段階 13 の後に、PaaS の画面(使用量のグラフ、アクセスログのタブ)をつなぐ。

## 受け入れ条件

- [ ] (E2E)CPU を使う Workload の使用量が、API で上がって見える。止めると下がる
- [ ] (E2E)Workload の使用量に、ほかの Workload の分が混ざらない
- [ ] (E2E)公開 URL を開くと、アクセスログに、その Route の行が、番号とパスつきで出る。クエリ文字列は DB にも残らない
- [ ] (E2E)watcher の権限が表のとおりで、`nodes/proxy` を持たない
- [ ] (単体)`UsageSource` を偽物に替えて、watcher の service のテストが、Kubernetes を使わずに通る
- [ ] `task check` と CI の E2E が通る

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 累計の差からの CPU の計算、累計が減った、同じ時刻が続いた、Instance が増えた、消えた | CPU の計算 | 単体 |
| ノードの 1 つが応えない、遅い、壊れた JSON を返す | 取る間隔 | 単体(偽の kubelet) |
| 証明書を確かめられないと失敗し、`KUBELET_INSECURE_TLS=true` のときだけ通る | kubelet の証明書 | 単体(偽の kubelet) |
| kubelet の時刻が変わらない間は書かない | 取る間隔 | 単体 |
| 信用しない所からの `X-Forwarded-For` と、前に足された偽の値を、接続元にしない | 本当の接続元の IP | E2E |
| 印の無い Pod と、実行基盤の Pod を数えない | 使用量の抽象化 | 単体 |
| `step` の平均と最大、点の上限、範囲の誤りは 400、無い Workload は 404 | 使用量の API | 単体、DB |
| 期間より古いものだけを消す。1 分ごとのまとめが、途中で止まってやり直しても、二重にならない | 保存 | DB |
| クエリ文字列を捨てる、無い Route を捨てる、1 分の上限、大きすぎるパスを切る、壊れた行 | アクセスログ | 単体、DB |
| 番号、パス、期間での絞り込みと、続きの読み込み | アクセスログの API | 単体、DB |
| Workload の鍵では 403 | Workload の鍵 | 単体(すべてのパスを回す) |
