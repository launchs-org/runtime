# 概念と用語

最終更新: 2026-12-27 15:31 JST

launchs で目指す形と、そこで使う言葉をまとめる。2026-12-19 時点の設計で、今のコードはまだこの形になっていない(末尾の「今のコードとの差」を参照)。

## 目指すもの

Kubernetes を隠して、Tenant の中に Workload、Volume、Route を宣言すれば、実行基盤がそのとおりに動かし続け、状態とログを返す仕組みを作る。

- 使う側(PaaS)は API を呼ぶだけで、Kubernetes を知らなくてよい。
- Workload は、1種類のコンテナを指定した数だけ動かすもの。動かし続ける `long_running` と、1回実行して終わる `job` がある。
- 外部への公開は Route、永続化するデータは Volume で、どちらも Workload とは別に作る。
- DB もアプリもワーカーも、それぞれ Workload として動かし、同じ Tenant の中で通信させる。この組み合わせで、たいていのシステムをデプロイできる。
  - 起動の順番(DB の後にアプリ、など)は実行基盤では管理しない。アプリは、接続先がつながるまでやり直す作りにする。job だけは、パイプラインで順番に実行できる(「パイプライン」の節)。
- 状態の監視、ログの収集と保存と削除(ローテーション)も実行基盤が行う。

## 全体の構成

```
利用者
  ↓
PaaS(paas-v3)       アプリ、デプロイ、リリース、ドメイン、設定の共有、ビルド、DB アドオン
  ↓ API で呼ぶ
実行基盤(runner)    コンテナを、指定どおりの中身と数で動かし続ける(ECS に相当)
  ↓ 使う
Kubernetes          配置、再起動、ネットワーク、ストレージ
```

- PaaS は Kubernetes を直接触らない。Kubernetes を操作するのは実行基盤だけにする。
- イメージはコンテナレジストリに置く。最初は公開イメージだけを使い、ビルドを作るときに自前のレジストリを用意する。

## 用語は層ごとに分ける

同じものを指していても、層ごとに言葉を分ける。Kubernetes の言葉は `cluster` 層の中だけで使う。

| 層 | 使う言葉 |
|---|---|
| PaaS | App、Release、Domain、Add-on など |
| 実行基盤 | Tenant、Workload、Spec、Instance、Volume、Route |
| Kubernetes | Namespace、Deployment、Job、Pod、Service、Ingress、PVC、ConfigMap、Secret |

Deployment、Service、Task は、Kubernetes、ECS、PaaS で意味がぶつかるので、実行基盤の用語には使わない。

## 実行基盤のリソース

```
Tenant t-1(= namespace)
 │
 ├─ Volume vol-1 ◄──── マウント ────┐
 │                                 │
 ├─ Workload api ── Spec v1, v2(現在)── Instance a, b
 │     │           (image、env、files、ports、mounts、health_check)
 │     └─ (ポートがあれば)Service: api.<namespace>.svc.cluster.local
 │                      ▲
 └─ Route api.example.com/ ──┘
```

| リソース | 役割 | 作る Kubernetes のもの |
|---|---|---|
| Tenant | 利用者の区切り。他の Tenant とは通信もリソースも分ける | Namespace、NetworkPolicy、ResourceQuota |
| Workload | 動かすものの本体。`long_running` はずっと存在し、`job` は1回の実行。名前、種類、台数、今の Spec の版を持つ | Deployment か Job、Service(ポートがあれば) |
| Spec | 何を動かすか。Workload ごとの版つきで、作ったら変えない | Pod のひな形、版ごとの ConfigMap と Secret |
| Instance | 実際に動いている1つ。DB には持たず、Kubernetes から読む | Pod |
| Volume | 永続化するデータの入れ物。Workload とは独立している | PVC |
| Route | クラスタの外からの HTTP の入口。ホスト名とパスを Workload のポートに向ける | Ingress |

Tenant 以外のリソースは、どれか1つの Tenant に属する。Tenant と PaaS の利用者や組織の対応は PaaS が持つ。

### Tenant

| 項目 | 内容 |
|---|---|
| `id` / `name` | namespace 名は ID から作る。name は表示用で、重複してよい(作成を送り直すと Tenant が2つできるので、PaaS が気を付ける) |
| `status` / `reason` | `creating` / `ready` / `deleting` と、その理由 |
| `quota` | 使える上限(CPU、メモリ、一時的なディスク、Volume の合計容量、Workload の数)。作成時と後からの変更で PaaS が指定する。省略したら環境変数の既定値を使う |

- 同じ Tenant の中の通信だけを許可する。他の namespace からの通信は NetworkPolicy で塞ぐ。
- 例外として、Ingress コントローラーの namespace からの通信は許可する。塞ぐと Route が使えなくなるため。この namespace は環境変数で指定する。
- Tenant から出ていく通信は、インターネット、クラスタの DNS、自分の Tenant だけを許可する。
  - 運用者は、環境変数 `EGRESS_ALLOWED_DESTINATIONS`(`namespace:port`)で、クラスタ内の宛先を足せる(クラスタ内に置いたレジストリに job から push するためなど)。すべての Tenant に効くので、認証のある宛先だけを足す。宛先の側の NetworkPolicy も、Tenant からの受け取りを許す必要がある。
  - クラスタ内のアドレスの範囲(Pod と Service の CIDR、ノード)とクラウドのメタデータ(`169.254.169.254`)は塞ぐ。塞がないと、kube-system、longhorn-system、実行基盤自身、Kubernetes の API サーバーに届いてしまうため。
  - 塞ぐアドレスの範囲は環境変数 `EGRESS_BLOCKED_CIDRS`(カンマ区切り)で指定し、必須にする(無ければ reconciler は起動しない)。クラスタごとに値が違うので、既定値に頼って穴が開くのを防ぐため。メタデータ(`169.254.169.254/32`)は指定が無くても常に塞ぐ。
  - 検証用の k3s では、Pod の CIDR(`10.42.0.0/16`)、Service の CIDR(`10.43.0.0/16`)、Docker のネットワーク(compose で範囲を固定する)を渡す。
- Tenant を削除すると、中の Workload、Volume、Route もすべて消す(namespace ごと消す)。Volume のデータも消え、取り返しはつかない。
  - このときは「Route が向いている Workload の削除は 409」「マウント中の Volume の削除は 409」のルールを適用しない。これらは個別に削除するときだけのルール。
- namespace には Pod Security の `baseline` を付ける(`pod-security.kubernetes.io/enforce=baseline`)。runner の作る manifest に誤りがあっても、特権コンテナや hostPath を Kubernetes が拒否するようにするため。root での実行は baseline でも許される。
- `quota` のうち CPU、メモリ、Volume の容量、一時的なディスクは Kubernetes の ResourceQuota にする。Workload の数は runner が DB で数えて確かめる(終わった `job` を数えないため)。料金プランに合わせて PaaS が値を決める。
  - CPU は上限(limits)を付けないので、ResourceQuota では CPU の確保量(requests)だけを数える。limits.cpu を数えると、上限の無い Pod が作れなくなるため。

### Workload

| 項目 | 内容 |
|---|---|
| `id` / `name` | ID は UUID v7。name は Tenant の中で一意で、Kubernetes 側のもの(Deployment、Job、Service など)の名前と DNS 名にもそのまま使う |
| `type` | `long_running`(動かし続ける)か `job`(1回実行して終わる) |
| `count` | `long_running` だけ。動かす数。0 で停止。作るときも 0 にでき、そのときは `stopped` から始まる。上限は「指定できる値の上限」の節 |
| `spec_version` | 今動かすべき Spec の版 |
| `restart_generation` | `long_running` だけ。再起動を指示した回数。API はこれを 1 増やすだけで、reconciler が反映する。Instance の `restarts`(Kubernetes が自動で再起動した回数)とは別物 |
| `observed_spec_version` | 全台への反映が終わった版。`spec_version` と同じなら反映済み |
| `status` | `long_running`: `progressing` / `running` / `degraded` / `stopped` / `deleting`<br>`job`: `running` / `succeeded` / `failed` / `deleting` |
| `reasons` | `degraded` などの理由の一覧 `[{code, message}]`(イメージが取れない、起動してすぐ落ちる、メモリ不足など)。Instance ごとに違う理由が出ていれば、すべて並べる。並び順は大事な順(待っても直らない理由 → 上限超過や空きノードが無い → イメージが取れない → すぐ落ちる)。どの Instance の理由かは Instance の一覧(`last_error`)で見る |
| `ready_count` | 実際に動いている数(Kubernetes から反映する) |
| `internal_address` | クラスタ内のアドレス。ポートが無ければ空 |
| `exit_code` / `finished_at` | `job` だけ。終了コードと終わった時刻 |

- `long_running` は Deployment で、`job` は Job で動かす。中身(Spec)の形はどちらも同じ。
- name は DNS の名前の制約に合わせる(英小文字で始まり、英小文字・数字・`-` だけで 63 文字以内)。作った後は変えられない。
- 削除中(`deleting`)の Workload と同じ name では作れない(409)。Kubernetes では、古いものが消え終わるまで同じ名前を使えないため。
- `job` の Workload は「1回の実行」そのもので、Spec は作成時の v1 だけを持つ。版の切り替え、巻き戻し、再起動はしない。
- `job` は、DB のマイグレーションやバッチ処理に使う。定期実行(cron)は後で考える。詳しくは「job」の節を参照。

### Spec

| 項目 | 内容 |
|---|---|
| `version` | Workload ごとに 1 から振る |
| `image` | イメージ。タグで指定されたら、受け取ったときに digest に固定して保存する。マルチアーキテクチャのイメージは、まとめた方(index)の digest に固定する(各ノードが自分のアーキテクチャのものを取る) |
| `command` / `args` | 省略可 |
| `env` | `[{name, value, secret}]` |
| `files` | `[{path, content, secret}]`。コンテナにファイルとしてマウントする |
| `ports` | `[{name, port, protocol}]`。protocol は `http` / `tcp` / `udp` |
| `resources` | CPU、メモリ、一時的なディスク(`cpu_millis`、`memory_mib`、`ephemeral_storage_mib`)。既定は CPU 0.25、メモリ 256Mi、一時的なディスク 1Gi。上限は「指定できる値の上限」の節 |
| `stop_grace_seconds` | 止めるときに、処理中の仕事を終えるまで待つ秒数。既定 30 秒、最大 300 秒 |
| `image_pull_auth` | 非公開レジストリの認証情報 `{username, password}`。秘密の値と同じく読み出せない。digest への固定と、ノードがイメージを取るときに使う。指定した版の Pod は毎回取り直す(`imagePullPolicy: Always`。取り直しのたびに、鍵が使えることを確かめるため)。鍵の無い Pod は `IfNotPresent` のままなので、ノードに残ったイメージを別の Pod が使えないようにするのは Kubernetes の役目で、1.35 以降(`KubeletEnsureSecretPulledImages` が既定で有効)が要る。1.34 以前では、イメージの名前と digest を知っていれば、同じノードで鍵なしに使える。`username` は 1024 バイトまで(`:` と制御文字は不可)、`password` は 16 KiB まで |
| `health_check` | `readiness` と `liveness`。Kubernetes(kubelet)が実行し、watcher が結果を読む |
| `mounts` | `[{volume, path, read_only}]`。volume は Volume の name で指す。path は重複できないが、mounts どうしは入れ子にできる(`/home/project` の中の `/home/project/data` に別の Volume)。files との重なりと、読み取り専用のつなぎ先の中に置くことは 400(起動できないため) |
| `api_permissions` | この Workload が実行基盤の API でできること(例: 同じ Tenant の Workload `api` の台数を変える)。「実行基盤の API の認証」の節を参照 |
| `deploy_timeout_seconds` | `long_running` だけ。反映を待つ時間。過ぎても準備ができなければ失敗とする。既定は 5 分 |
| `retries` | `job` だけ。失敗したときにやり直す回数。既定は 3 |
| `timeout_seconds` | `job` だけ。実行時間の上限。超えたら止めて失敗にする。既定は 1 時間 |

以下の版の扱いは `long_running` のもの。`job` は「job」の節を参照。

- 中身(イメージ、env、files)を変えるときは、新しい版を作って `spec_version` を切り替える。Kubernetes ではローリング更新になる。
- 新しい版を作るのは、中身が今の版と違うときだけにする。同じ中身を送られたら、版を作らずに今の版を返す。PaaS が要求を送り直しても、意図しない再起動が起きないようにするため。
  - 比べるのは、イメージを digest に固定した後の中身(`image_pull_auth` を含む)。env、files、ports、mounts、api_permissions の並び順は比べない(command と args は比べる)。
  - 秘密の値は暗号化すると毎回違う値になるので、今の版を復号して、暗号化する前の値で比べる。
- 中身を変えずに入れ替えたい(再起動したい)ときは、`POST /workloads/{id}/restart` を使う。版の履歴を、中身の変更だけにしておくため。ローリング更新で順に入れ替える(`kubectl rollout restart` と同じ仕組みで、Pod のひな形の注釈に `restart_generation` を書く)。
- 台数だけを変えるときは Workload の `count` を変える。Spec は作らない。
- 巻き戻しは `spec_version` を古い版に向け直す。新しい版を送るときと同じ確認(Route が使っているポート、マウントする Volume、権限)を行う。
  - 古い版の ConfigMap と Secret を掃除で消していても、DB に中身があるので reconciler が作り直す。
- タグ(`nginx:latest` など)で指定されたイメージは、Spec を受け取ったときに実行基盤がレジストリに問い合わせて digest に固定する。タグは後から中身が変わるので、そのままだと作り直された Instance だけが新しい中身を取り、同じ版で中身が混ざるため。同じ版なら必ず同じ中身になり、巻き戻しも正確になる。
  - タグの最新を使いたいときは、同じ Spec を送り直す。digest が変わっていれば新しい版になる。
  - レジストリにイメージが見つからなければ、Spec を受け付けない(400)。
- Spec は他のものを参照せず、中身をすべて持つ。設定を複数の Workload で共有したいときは、PaaS が中身をコピーして各 Spec に入れる。
- `env` と `files` の大きさは、合わせて 1MiB までにする(ConfigMap と Secret の上限)。
- ConfigMap と Secret は版ごとに作り、`immutable: true` を付ける。上書きすると、ローリング更新中の古い Instance に新しい設定が届いてしまい、巻き戻しもできなくなるため。

### 結果の知らせ方

- 作成や更新の API は、DB に書いた時点で 202 を返す。クラスタへの反映は reconciler が後で行う。
- PaaS は `GET /workloads/{id}` で `spec_version`、`observed_spec_version`、`status`、`reasons` を見て、反映の完了や失敗を知る。
- 2つの版が同じで `status` が `running` なら成功。台数、版、再起動を変えた直後は、watcher がその変更を見るまで `progressing` を返すので、変える前の `running` と取り違えることは無い。通知(webhook)は後で足す。
- 失敗は次の3つで判断する。
  - 時間切れ: `deploy_timeout_seconds` の間に、新しい版が `count` 台とも準備できなければ失敗。watcher が、反映の途中になった時刻(`unready_since`)から `deploy_timeout_seconds` を測る(下限は 30 秒)。Kubernetes の `progressDeadlineSeconds` は使わない(判断を1か所に置き、測り始めを DB に残して、watcher が再起動しても測り直さないため)。
  - 落ち着くまで待つ: readiness が通ってから 10 秒通り続けて、はじめて準備できたとみなす(`minReadySeconds`)。起動直後だけ動いてすぐ落ちるアプリを、成功と誤判定しないため。
  - 待っても直らない理由: 新しい版の Instance に `InvalidImageName`、`CreateContainerConfigError`、`OOMKilled` が出たら、時間切れを待たずに失敗にする。`ImagePullBackOff` のように一時的なこともある理由は、ここに入れない。
- `reasons` には、Pod の理由を判断の前から入れる。PaaS はそれを見て、早めに見切ることもできる。
- 失敗しても実行基盤は前の版に戻さない。`degraded` と `reasons` を報告するだけで、戻すかどうかは PaaS が決める。
  - 通常は、失敗している間も古い版が動き続ける。ただしローリング更新は Kubernetes の既定(maxUnavailable と maxSurge が 25%)なので、`count` が 4 以上だと古い版の一部(最大 25%)は止まったままになる。
  - 更新中は新しい版が一時的に多く動く(最大 25%)ので、Tenant の上限ぎりぎりだと新しい版を作れず、`deploy_timeout_seconds` で `degraded`(理由は上限超過)になる。
  - 専有の Volume を使う Workload は古い版を先に止めるので、失敗している間は止まったままになる。
- デプロイが終わった後に Instance が落ちたときは、まず Kubernetes の作り直しを待つ。それでも `ready_count < count` が 1 分続いたら `degraded` にして `reasons` を付け、直ったら `running` に戻す。作り直しても直らない例: すぐ落ちる、ノードが止まって専有の Volume が外れない、空いているノードが無い。

### ヘルスチェック

| 種類 | 意味 | 失敗したとき | 省略したとき |
|---|---|---|---|
| `readiness` | 通信を受けられる状態か | その Instance に通信を流さない。デプロイの成否もこれで判断する | `http` か `tcp` のポートがあれば、TCP 接続で確認する |
| `liveness` | 生きているか | Instance を再起動する | 確認しない(誤って再起動を繰り返すのを防ぐため) |

- 確認の方法は `http`(パスへの GET)、`tcp`(接続)、`command`(コンテナ内でコマンドを実行)から選ぶ。
- 起動が遅いアプリのために、確認を始めるまでの猶予秒数を持たせる。

### job

- `job` の Workload は1回の実行そのもの。作ったら1回だけ実行する。
- Spec の差し替えと巻き戻しは受け付けない(409)。もう一度実行したいときは、Spec を渡して新しい `job` の Workload を作る。
  - name は Tenant の中で一意なので、同じ名前で作り直すときは先に古いものを削除する。
- 失敗(0 以外で終了)したら、`retries` の回数までやり直す。全部失敗したら `failed`。
- `timeout_seconds` を超えたら止めて `failed` にする。固まったり無限ループになったりした job が、リソースを使い続けないようにするため。
- `InvalidImageName` など、待っても直らない理由が出たときは、やり直さずに `failed` にする(`long_running` と同じ)。
- 途中で止めたいときは、Workload を削除する(停止 = 削除)。実行中の Job と Pod を止めて消し、DB の行も消す。
- 終わったら、watcher が結果(成功か失敗か、終了コード、終わった時刻、コンテナが `/dev/termination-log` に書いた文字列 `output`)を DB に記録する。reconciler は、結果を記録してから 30 秒後に Kubernetes の Job と Pod を消す(すぐ終わる job のログを集められるようにするため)。
- 同じ job を2回実行しない。始めた後で Job が無くなっていたら(手で消されたなど)、作り直さずに `failed` にする。Workload と結果は、PaaS が削除するまで残る。
  - Kubernetes の自動削除(`ttlSecondsAfterFinished`)は使わない。結果を記録する前に消えることがあるため。
  - Pod を消してもログが残るように、ログは実行基盤が集めて別に保存する(「ログ」の節)。
- 終わった `job`(`succeeded` と `failed`)は、専有の Volume の「マウント中」にも、Tenant の上限の Workload の数にも数えない。実際にはもう何も動いていないため。job で Volume にデータを入れてから、別の Workload でその Volume を使える。

### パイプライン

job を順番に実行する 1 回分。定義は PaaS が持ち、実行基盤は渡された step を実行するだけで、定義を保存しない。

| 項目 | 内容 |
|---|---|
| `name` | Tenant の中で一意。step の Workload の name は「パイプラインの name - step の name」(63 文字まで) |
| `steps` | 実行順の `{name, spec}`。spec は job の Spec。20 個まで |
| `timeout_seconds` | 作成からの全体の制限時間。既定 1 時間 |
| `workspace` | `{size_gib, path}`。省ける。専有の Volume を作り、全部の step にマウントして、終わったら消す |
| `status` | `running` / `succeeded` / `failed` / `deleting`。`failed` の `reason` は `step_failed` か `timeout` |

- step は `job` の Workload で、作成時に全部作る。並列と依存の指定は無く、一覧の順に 1 つずつ実行する。順番待ちは `pending`、前の失敗か全体の時間切れで実行しないものは `skipped`。
- 順番待ちの step には、Job が無い。60 秒の `create_failed` も job の `timeout_seconds` も、始めてから数える。
- 全体の制限時間を超えると、動いている step は `failed`(`job_timeout`)、残りは `skipped`。
- 秘密の値は step の Spec の中だけに持つ。パイプライン全体に渡す値は無い。
- step は単独で削除できない(409 `pipeline_step`)。パイプラインを削除すると、実行中なら中止して、step と workspace を消す。終わったパイプラインは、PaaS が削除するまで残る。
- パイプラインの API は PaaS の鍵だけ。step も Workload の数の上限に数える(終わったものは数えない)。workspace は Volume の容量の上限に数える。
- 専有の Volume は、同じパイプラインの step どうしなら、まとめて指せる(同時には動かないため)。workspace は、ほかの Workload から指せない。
- 次の step は、前の step の成功を記録したら始める(終わった Pod が消えるのは待たない)。終わった Pod の Volume は Kubernetes が外すが、次の Pod が別のノードに置かれると、付け替えの間だけ起動を待つことがある。

### Instance

| 項目 | 内容 |
|---|---|
| `id` | Pod 名 |
| `spec_version` | 動かしている版。ローリング更新中は新旧が混ざる |
| `state` | `starting` / `running` / `failed` / `terminated` |
| `restarts` / `started_at` / `last_error` | 再起動の回数、起動した時刻、終了コードや OOMKilled など |

### 履歴

- 状態の履歴: Workload の状態、使える数、理由、あるべき状態(台数、版、再起動)が変わるたびに1件残す。いつ落ちて、いつ直ったかを後から調べられるようにするため。`GET /workloads/{id}/events`。
- 終わった Instance: コンテナが終わるたびに、Pod 名、版、始まりと終わりの時刻、終了コード、理由を1件残す。Pod 名で、消えた Instance のログも読める。`GET /workloads/{id}/instance-exits`。
- どちらも既定で 30 日(環境変数 `EVENT_RETENTION_DAYS`)、Workload ごとに 1000 件まで残す。Workload を消すと一緒に消える。
- 状態は、変化の通知を受けてから見に行くので、ごく短い間に落ちて直ったものは、状態の履歴に出ないことがある(終わった Instance には出る)。

### 使用量

- Workload ごとの CPU、メモリ、通信量を集め、グラフにできる形で返す。`GET /workloads/{id}/usage`。
- 実行環境が測り直す 10 〜 20 秒ごとの値を 24 時間、1 分ごとの平均と最大を既定で 7 日(環境変数 `USAGE_RETENTION_DAYS`)残す。Workload を消すと一緒に消える。

### Volume

| 項目 | 内容 |
|---|---|
| `id` / `name` | name は Tenant の中で一意で、PVC の名前にそのまま使う。Workload の name と同じ制約(DNS の名前、変更不可、削除中と同じ name は 409) |
| `size_gib` | 容量。増やせるが減らせない |
| `shared` | false: 専有(ReadWriteOnce)、true: 共有(ReadWriteMany) |
| `status` / `reason` | `creating` / `ready` / `resizing`(容量を増やしている間) / `deleting` と、その理由 |

- ストレージクラスは環境変数で指定する。既定は Longhorn を想定する。
- Workload を消しても、Spec を差し替えても、Volume は残る。
- 共有の Volume は、同じ Tenant の複数の Workload からマウントできる。
- 専有の Volume は、1つの Workload からしかマウントできない。2つ目の Workload からのマウントは 409 で断る。
- 専有の Volume をマウントする Workload は、`count` を 1 までにする(2 以上は 409)。更新は Recreate(古いのを止めてから新しいのを起動)にする。2台が同時に同じディスクに書かないようにするため。
- マウントしている Workload がある Volume の削除は 409 で断る。
- 巻き戻し先の Spec が、既に消した Volume を指している場合は 409 で断る。PaaS が同じ name の Volume を先に作れば巻き戻せる(データは戻らない)。Spec は Volume を name で指すので、作り直せばそのままつながる。
- バックアップ(Longhorn のスナップショット)は実行基盤の機能として後で作る。PaaS には持たせない。
- StatefulSet は使わない。Instance ごとに専用のディスクが要る構成(DB のクラスタなど)は、PaaS の DB アドオンの領域とする。

### Route

| 項目 | 内容 |
|---|---|
| `id` | Kubernetes の Ingress の名前は ID から作る(Route は名前を持たない) |
| `host` | 公開するホスト名 |
| `path` | パスの前方一致(例: `/`、`/api`)。`/` で区切った部分ごとに比べ、複数が当たれば長い方。使える文字は英数字と `-._~/` だけ |
| `workload_id` | 向け先の Workload |
| `port` | Spec の `ports` の名前。protocol が `http` のものだけ指定できる |
| `status` / `reason` | `creating` / `ready` / `deleting` と、その理由 |

- Route は Workload の Service を指す。Workload とは独立していて、別の Workload に付け替えられる。
- Route が向いている Workload の削除と、Route が使っているポートを無くす Spec の更新(巻き戻しも含む)は 409 で断る。PaaS が先に Route を消すか付け替える。
- 向けられるのは `long_running` の Workload だけ。`job` に向けようとしたら断る(すぐ終わって消えるため)。
- 1つの host は1つの Tenant だけが使える。同じ host とパスの組み合わせは作れない。
- WebSocket も通す。
- 向け先の Workload が `count: 0` で止まっているときや、動いている Instance が無いときは 503 を返す。
- アクセスログを Route ごとに残す(時刻、メソッド、パス、番号、応答時間、大きさ、接続元)。URL の `?` から後ろ、ヘッダー、Cookie は残さない。既定で 7 日。応答を返し終わったときに出るので、WebSocket は切れてから出る。
- 後で足したいもの: メンテナンスページ。

## API の形

詳しくは `runner/docs/openapi.yaml`(設計中。今の runner はまだこの API ではない)。

- 作成と一覧は Tenant の下のパス(`POST /api/v1/tenants/{id}/workloads`)で、それ以外は ID で直接指す(`GET /api/v1/workloads/{id}`)。削除して同じ name で作り直しても、PaaS が持っている ID が別のものを指さないようにするため。
- 操作ごとに API を分ける。台数は `PATCH /workloads/{id}`、デプロイは `POST /workloads/{id}/specs`、再起動は `POST /workloads/{id}/restart`、巻き戻しは `POST /workloads/{id}/rollback`。権限(`api_permissions`)を操作ごとに分けやすくするため。
- 同じものを同時に更新したときは、後から書いた方が勝つ。版の指定(ETag と If-Match)による競合の検出はしない。
- 数は単位を名前に入れた整数で表す(`cpu_millis`、`memory_mib`、`size_gib`、`*_seconds`)。Kubernetes の書き方("250m"、"256Mi")を API に出さないため。
- エラーは `{error: {code, message, details}}`。`code` は PaaS が判断に使う変わらない文字列。

## 指定できる値の上限

PaaS が指定できる値の上限。環境変数で変えられ、超えた値は 400。小さなクラスタでも安全な値を既定にし、足りなければ環境変数で上げる。Tenant の `quota`(Tenant 全体の上限)とは別に、1つの Workload や Volume ごとに設ける。ノードに載らない大きさの Pod が作られ、`degraded` になるまで気づかないのを防ぐため。

| 値 | 環境変数 | 既定 |
|---|---|---|
| `count` | `MAX_COUNT` | 100 |
| `cpu_millis` | `MAX_CPU_MILLIS` | 4000(4 コア) |
| `memory_mib` | `MAX_MEMORY_MIB` | 8192 |
| `ephemeral_storage_mib` | `MAX_EPHEMERAL_STORAGE_MIB` | 10240 |
| Volume の `size_gib` | `MAX_VOLUME_GIB` | 1000 |
| `deploy_timeout_seconds` | `MAX_DEPLOY_TIMEOUT_SECONDS` | 3600(1 時間) |
| job の `timeout_seconds` | `MAX_JOB_TIMEOUT_SECONDS` | 86400(24 時間) |
| job の `retries` | `MAX_JOB_RETRIES` | 10 |
| `stop_grace_seconds` | (変えられない) | 300 |

## 実行基盤の API の認証

スケーラーのように、実行基盤の上で動く Workload からも実行基盤の API を呼べるようにする。PaaS を経由させないのは、仕組みを足すたびに PaaS に中継の API を作らずに済ませ、PaaS が止まってもスケーリングなどが止まらないようにするため。

| 鍵 | 使う側 | できること |
|---|---|---|
| PaaS の鍵 | PaaS | すべて。環境変数で1つ設定する |
| Workload の鍵 | 実行基盤の上で動く Workload | Spec の `api_permissions` の範囲だけ。自分の Tenant の中に限る |

- 実行基盤が持つのは機械どうしの認証だけ。利用者、パスワード、ログインは PaaS の仕事のまま。
- Workload の鍵は Spec の版ごとに実行基盤が作り、その版のコンテナに環境変数(`LAUNCHS_API_TOKEN` と `LAUNCHS_API_URL`)で渡す。ローリング更新中も、各 Instance は自分の版の権限で動く。
- DB には鍵のハッシュだけを持つ。
- 有効なのは、今の版と、ローリング更新でまだ動いている古い版の鍵だけ。古い版の Instance が無くなったら、その版の鍵は使えなくする。漏れた古い鍵が使われ続けないようにするため。巻き戻したときは、その版の鍵を作り直す。Workload を消すと、すべての鍵が使えなくなる。
- 権限を与える操作は PaaS の鍵だけができる。`api_permissions` を含む Spec を送ること、権限の変わる巻き戻しがこれに当たる。Workload が自分より強い権限の Workload を作って、権限を広げられないようにするため。
- `api_permissions` を持つ Workload だけ、実行基盤の API への通信を NetworkPolicy で許す(他のクラスタ内の通信は塞いだまま)。
- 権限は Spec に持たせるので、変えるときは新しい版になり、再起動する。巻き戻すと権限も戻る。

## API の呼び出し回数

- Workload の鍵ごとに、呼べる回数を制限する(既定は 1 秒に 5 回、一度に 10 回まで。環境変数 `WORKLOAD_KEY_RATE_LIMIT` と `WORKLOAD_KEY_RATE_BURST`)。超えたら 429(`rate_limited`)で、`Retry-After` を付ける。Workload が際限なく呼んで runner と DB を重くし、他の Tenant に影響するのを防ぐため。
- 数えるのは runner の1台ごと(メモリの中)。runner の台数の分だけ緩くなるが、DB や別の仕組みを使わずに済む。
- PaaS の鍵は信頼して制限しない。

## ログ

- ログの収集、保存、古いものの削除(ローテーション)、取得の API は実行基盤が受け持つ。PaaS は API を呼ぶだけでログを見られる。
- 終わって Pod を消した `job` のログも、保存期間の間は見られるようにする。
- 削除した Workload のログも、保存期間が過ぎるまで残す。止めた(削除した)job のログを後で調べられるようにするため。削除した Workload のログは `GET /tenants/{id}/logs?workload_id=...` で取得する。Tenant を削除したときは、ログも 1 時間以内に消す(logger が消す)。
- 集めるのは、コンテナの標準出力と標準エラーだけ。ファイルにログを書くアプリは、標準出力に出すように設定してもらう。
- 保存先は PostgreSQL で、実行基盤の「あるべき状態」を持つ DB と同じものを使う。各ノードで動く Fluent Bit が集めて HTTP で logger(ログを受け取るサービス)に送り、logger が Tenant、Workload、Instance ごとの列に分けてまとめて書き込む。
  - Fluent Bit から直接 DB に書かないのは、Fluent Bit が決まった形(tag、時刻、JSON)のテーブルにしか書けないことと、受け取り方(長すぎる行を切る、後で量の上限を足すなど)を Go で制御したいため。Fluent Bit に DB の接続先を渡さずにも済む。
  - Kubernetes の API(`pods/log`)で watcher が集める案は採らない(2026-12-19)。API で読めるのは今のログファイルだけなので、watcher が止まっている間にファイルが切り替わるとその分を取りこぼし、コンテナごとに API サーバー経由の接続を張るので、規模が大きくなると API サーバーと watcher に負荷が集まるため。
  - logger は、Fluent Bit が `Authorization` ヘッダーで送る共有の鍵(環境変数 `LOGGER_INGEST_KEY`)を確かめる。さらに NetworkPolicy で、logger には Fluent Bit からしか届かないようにする。偽のログを書き込まれないようにするため。
  - logger は Kubernetes の権限を持たない。どのログがどの Workload のものかは、Fluent Bit が付ける Pod のラベル(`launchs.org/tenant-id` など)で分ける。
  - logger は、ログの古いパーティションの削除と、消した Tenant のログの削除も行う。テーブルの形は `dev-docs/database.md` にある。
  - 日ごとのパーティションに分けて保存する。古い日の分は行を1つずつ消さずに丸ごと捨てられるので、ローテーションが軽く済む。
  - ログの量が多いと DB が重くなり、他の処理に影響する。Tenant ごとのログの量の上限は今は設けない(2026-12-19 に判断)。多くなったら、上限を設けるか保存先を分けることを考える。
- 保存期間は実行基盤の全体で1つ(環境変数、既定 7 日)。Tenant ごとには変えない。日ごとのパーティションを丸ごと捨てるには、どの Tenant のログも同じ日に期限が来る必要があるため。ノードの上のログファイルは kubelet が切り替える(既定 10MiB × 5 ファイル)。
- 取得は `GET /workloads/{id}/logs`。期間、Instance、件数を指定でき、`follow=true` で新しいログを Server-Sent Events で流し続ける。切れたら `Last-Event-ID` で続きから受け取れる。

## ポートと公開

| protocol | 同じ Tenant の中(Service) | クラスタの外(Route) |
|---|---|---|
| `http` | 使える(TCP) | 使える |
| `tcp` | 使える | 使えない |
| `udp` | 使える | 使えない |

- Service は実行基盤が Workload ごとに自動で作る。PaaS からは渡さない。ポートが無い Workload には作らない。
- クラスタ内のアドレスは `<Workload 名>.<namespace>.svc.cluster.local`(後ろの `cluster.local` は、クラスタに合わせて環境変数 `CLUSTER_DOMAIN` で変える)。Kubernetes の DNS が解決するので、実行基盤は何もしない。同じ Tenant の中からは `<Workload 名>` だけでも届く(例: `mysql:3306`)。
- TCP と UDP をクラスタの外に公開することはしない。

## 秘密の値

- `env` と `files` の `secret: true` の項目は、ConfigMap ではなく Secret に入れる。
- API の応答では値を返さず、`secret: true` だけを返す。ログにも出さない。
- DB には暗号化して保存する(AES-GCM)。暗号化した値には、どの鍵で暗号化したか(鍵の ID)を付ける。鍵の入れ替えを後で足せるようにするため。鍵は環境変数で渡し、Kubernetes の Secret を作るときだけ復号する。DB やそのバックアップが漏れても、値が読めないようにするため。対象は `secret: true` の `env` と `files`、`image_pull_auth`。

## 利用者のコンテナの権限

- 利用者のコンテナは、すべて RuntimeClass で隔離したランタイム(gVisor など)の上で動かす。使う RuntimeClass の名前は環境変数で指定する。
  - root でないと動かないイメージ(mysql や nginx の公式イメージなど)も、そのまま動かせる。root であってもホストに影響しないため。
  - root でないコンテナも、カーネルの脆弱性を使ってホストへ抜け出す危険があるので、区別せずに隔離する。
  - 隔離したランタイムは速度が落ちることがあり、一部のアプリは動かないことがある。
- メモリは確保量と上限を同じにする。CPU は確保量だけを決めて上限は設けず、ノードが空いていれば使わせる。
- 一時的なディスク(コンテナ内に書いたファイルやログ)にも上限を付ける。超えた Instance は Kubernetes が追い出す。上限が無いと、1つのコンテナがノードのディスクを使い切り、同じノードの他の Tenant も止まるため。残したいデータは Volume に置く。
- 利用者のコンテナには ServiceAccount のトークンを渡さない(今と同じ)。
- `job` は、Spec の `profile: rootless_build` で、rootless のイメージのビルドに要るシステムコール(user namespace と mount)だけを追加で許せる。
  - namespace の `baseline` は緩めず、その Pod にだけ、ノードに置いた seccomp のプロファイル(`Localhost`)を指定する。
  - 自由な `securityContext` は受け付けない。何が緩むかを、実行基盤が決めておくため。
  - 指定できるのは PaaS の鍵だけ(Spec を送る API が PaaS の鍵だけのため)。何を動かすかは制限しないので、PaaS が決める。
  - `long_running` では使えない。外から通信を受けるアプリが乗っ取られたときに、カーネルへの攻撃の面が広がるため。
  - AppArmor を使うノードには、まだ対応していない。

## 状態の合わせ方(reconcile)

- 3つのサービスで、DB を真ん中にして向きで仕事を分ける。DB の内容を常に正とする。

| サービス | 向き | 仕事 | DB で書く列 | Kubernetes の権限 |
|---|---|---|---|---|
| runner | API → DB | あるべき状態を受け取って書く | あるべき状態(Spec、count など) | 読むだけ(Instance の取得。ログは DB から読む) |
| reconciler | DB → Kubernetes | 作る、変える、消すよう指示する、DB に無いものを消す | ほぼ書かない(作ったものの記録だけ) | 書き込み |
| watcher | Kubernetes → DB | `ready_count`、`status`、`reason`(Workload は `reasons`)、`observed_spec_version` の書き戻し、失敗の判断、job の結果の記録、削除の完了の確認 | 状態の列 | 読むだけ |

- ログは別の流れで、logger が Fluent Bit から受け取って `logs` テーブルに書く(書くのは logger だけ)。
- 同じ列を2つのサービスが書かないようにする。競合を起こさないため。どの列を誰が書くかは `dev-docs/database.md` にある。
- 順番が要る処理は、DB の状態を経由してつなぐ(例: watcher が job の結果を記録 → reconciler がそれを見て Job を消す)。
- 分けるのは、watcher を読むだけの権限にできることと、片方が止まってももう片方が動き続けるため。
- クラスタにあって DB に行が無いもの(runner の印 `app.kubernetes.io/managed-by=runner` が付いたもの)は、Volume も含めて消す。
  - 普段は起きない。DB を古いバックアップから戻したときや、空の DB や別の DB につないだときに起き、そのときは行の無いものがすべて消える。
- DB とクラスタの取り違えを防ぐため、初めて起動したときにクラスタを識別する ID(kube-system の UID)を DB に記録する。以後、DB とクラスタの組み合わせが違えば、reconciler と watcher は何もせずに止まる。古いバックアップから戻した場合は防げない。
- 実行基盤の新しいバージョンを動かすときは、初期化処理で、動いているものが最新の作り方(manifest の組み立て方)と変わっていないかを確かめ、変わっていれば置き換える。`migrate` の後、runner、reconciler、watcher より先に、reconciler のイメージの `migrate-manifests` が行う(manifest の組み立てが reconciler にあるため)。古い reconciler は、先に止める。
  - 比べるのは manifest のハッシュ。Kubernetes に送るときに、送った manifest のハッシュを注釈(`launchs.org/manifest-hash`)に書いておき、初期化処理で DB から作り直した manifest のハッシュと比べる。
  - Kubernetes にある YAML をそのまま比べないのは、Kubernetes が既定値や管理用の情報を書き足すので、毎回「変わった」になるため。
  - 置き換えたときに再起動するかは Kubernetes に任せる。Pod のひな形が変わったときだけ再起動(ローリング更新)になり、ラベルの追加などでは再起動しない。
  - 一斉に再起動しないよう、一度に置き換える数を絞る。
  - 置き換えがすべて終わる(ローリング更新が終わる)まで待ってから、runner、reconciler、watcher を起動する。Workload が多いと、起動に時間がかかる。
  - 置き換えた Workload のローリング更新が `deploy_timeout_seconds` を過ぎても終わらなければ、その Workload を `degraded`(理由: 作り方の移行に失敗)にして、残りの置き換えを続ける。1つの失敗で実行基盤全体が起動できなくならないようにするため。失敗した Workload は人が対応する。
  - watcher はまだ起動していないので、ローリング更新が終わったかは `migrate-manifests` 自身が確かめる。状態の列(`status` など)は普段は watcher だけが書くが、この間は watcher が動いていないので、`migrate-manifests` が書いても競合しない。
  - selector など、Kubernetes が後から変更を拒む項目は最初に決めて変えない。変えるときは、作り直しの手順をその都度用意する。
- runner、reconciler、watcher は、どれも複数台で動かしてよい。reconciler と watcher は、それぞれ PostgreSQL のロックでリーダーを1台選び、その1台だけが動く。
  - 接続が切れたことに PostgreSQL が気づくまでの間、古いリーダーと新しいリーダーが同時に動くことがある。2台が同時に動いても壊れないように、Kubernetes の更新には必ず resourceVersion を付けて(先に変えられていたら失敗させる)、DB の更新は行ロックで守る。接続には `idle_in_transaction_session_timeout` などを付けて、切断に早く気づかせる。

## 削除

- Tenant、Workload、Volume、Route は、どれも同じ流れで消す。runner が行を `deleting` にし、reconciler が Kubernetes に削除を指示し、watcher が消え終わったことを確かめて行を消す。作成も同じく、watcher が使える状態になったのを確かめて `ready`(Workload は `running` など)にする。
- Workload の Kubernetes のもの(ConfigMap、Secret、Service)には、Deployment(か Job)を持ち主とする ownerReferences を付ける。持ち主を消せば、残りは Kubernetes が消す。
- 消し終わったことを watcher が確認して、DB の行を消す。
- 古い版の ConfigMap、Secret、`specs` の行は、今の版と、新しい方から 10 個(環境変数 `SPEC_HISTORY_LIMIT`)だけを残して消す。消した版には巻き戻せない(404)。

## 実行基盤自身の監視

runner、reconciler、watcher、logger、migrate は、OpenTelemetry(OTel)でメトリクス、トレース、ログを出す。

- コードは OTel の SDK だけで書き、OTLP で送る。送り先は OTel の標準の環境変数(`OTEL_EXPORTER_OTLP_ENDPOINT`、`OTEL_SERVICE_NAME` など)で決める。Datadog に送るときは、Datadog Agent(か OTel Collector)の OTLP の受け口に向ける。作るのを1通りで済ませ、送り先を環境変数だけで変えられるようにするため。
- 送り先が設定されていなければ OTLP では送らず、ログは標準出力の JSON だけにする。手元の開発で、受け口を立てなくても動くようにするため。
- ログは標準出力に JSON で出し、OTLP でも送る。どちらにもトレースの ID を付け、トレースとログを結び付けられるようにする。
- トレースは、API の1回の呼び出しと reconcile の1回ごとに作り、DB、Kubernetes、レジストリへの問い合わせを、その中の区間として記録する。
- 主なメトリクス:
  - runner: API の呼び出しの数、応答時間、エラーの数(パスのひな形と HTTP の番号ごと)、回数の制限で断った数
  - reconciler: 1回の reconcile にかかった時間、失敗の数(Step ごと)、Kubernetes への書き込みの数、DB に無いものを消した数
  - watcher: 1回の確認にかかった時間、状態ごとの Workload の数
  - reconciler と watcher: リーダーかどうか(0 か 1)
  - logger: 受け取ったログの行数、切った行の数、書き込みの失敗の数、書き込みの遅れ
  - 共通: DB の接続の数と待ち時間
- 秘密の値(env と files の `secret: true`、鍵、`image_pull_auth`)は、ログにもトレースの属性にも入れない。
- Tenant や Workload の ID はメトリクスのラベルに入れない。数が多いと、メトリクスの保存先が重くなるため。トレースとログには入れてよい。
- メトリクスを集める仕組みとアラートは、運用で用意する(実行基盤には含めない。`dev-docs/operations.md`)。
- 検証用の環境では OTel Collector を置き、受け取ったものを標準出力に出して確かめる。

## Kubernetes のバージョン

- 実行基盤のバージョンごとに、動かせる Kubernetes のバージョンの範囲をコードに持つ(今は 1.32 から 1.36)。
- migrate は起動時に Kubernetes のバージョンを確かめ、範囲の外なら失敗して、他のサービスを起動させない。Kubernetes が消した古い API を使って、途中で動かなくなるのを防ぐため。
- Kubernetes を上げるときは、先に実行基盤を新しい Kubernetes に対応するバージョンにしてから、Kubernetes を上げる。手順は `dev-docs/operations.md` にある。

## 前提

- Ingress コントローラーがあり、インターネットからの通信はそこまで届いている。
- TLS は Ingress コントローラーの手前で終端されている。
- 公開に使うホスト名の DNS は、Ingress コントローラーに向いている。実行基盤は DNS を操作しない。
- ReadWriteMany に対応したストレージ(Longhorn など)がある。
- 利用者のコンテナを隔離するための RuntimeClass(gVisor など)がある。
- NetworkPolicy が効く CNI を使っている。利用者に公開する環境では、次の2つを満たすこと。
  - Pod のプロセスが動き始める前に制限が効く(後から効く CNI では、起動直後に張った接続が残る)。
  - IPv6 とリンクローカルの通信も止める(使わないなら、ノードで Pod からの IPv6 を捨てる)。
  - k3s の標準構成(組み込みの kube-router)は、どちらも満たさない(2026-12-22 に実測)。開発と検証にだけ使う。
- 実行基盤の PostgreSQL のバックアップは、実行基盤の外(運用)で取る。DB が常に正なので、古いバックアップから戻すと、その後に作ったものはクラスタから消える。
- runner、reconciler、watcher、migrate の権限は(詳しくは `dev-docs/rbac.md`。logger は Kubernetes の権限を持たない。Fluent Bit は Pod のラベルを読む権限だけ)、上の表のとおり分けたうえで、使う種類(Namespace、Deployment、Job、Pod、Service、Ingress、PVC、ConfigMap、Secret、NetworkPolicy、ResourceQuota、Event)と操作だけを ClusterRole で許す。作り方の移行は reconciler のイメージで動き、reconciler と同じ権限を使う。migrate は kube-system の namespace を読むだけ。watcher は失敗の理由(空きノードが無い、上限超過など)を Event から読む。cluster-admin は使わない。乗っ取られたときの被害を小さくするため。

## 検証用の環境(task k3s:up)

- Traefik を有効にして、Route を確かめられるようにする(今は `--disable traefik` で止めている)。
- Volume は k3s 付属の `local-path` で、専有だけを確かめる。ストレージクラスは環境変数で `local-path` を指定する。共有の Volume は、Longhorn のある環境で確かめる。
- RuntimeClass の環境変数は空にして、普通のランタイムで動かす。gVisor での確認は、入っている環境で行う。

## 実行基盤がやらないこと

利用者、課金、ビルド、App、Release の意味づけ(どのコミットを誰がデプロイしたか)、設定の共有、ドメインの所有確認、DB アドオン。これらは PaaS の仕事にする。

## 未決のこと

今は無い。

## 後で考えること(今は対象外)

- 自動スケール(スケーラーを Workload として作り、実行基盤の API で台数を変える形を想定)
  - スケーラーと PaaS の両方が同じ Workload の `count` を書くと、後から書いた方が勝つ。スケーラーに任せた Workload の `count` を PaaS が触らない決まりが要る。
- 定期実行(cron)
- ポート転送、GPU
- Docker Hub の取得回数の制限
- 秘密の値を暗号化する鍵の入れ替え

ノードの指定(配置先の指定)はしない。

## 今のコードとの差

- `deployments` を `workloads` に改名する(API、テーブル、model)。
- Tenant を追加し、namespace を固定の設定(`K8S_NAMESPACE`)から Tenant ごとに変える。
- Spec を Workload から分けて、版を持たせる。
- Volume と Route を追加する。
- watcher を reconciler と watcher に分け、reconciler を新しいサービスとして `compose.yaml` と `Taskfile.yml` に足す。
- 実行基盤の API に、PaaS の鍵と Workload の鍵による認証を足す。
- ログの収集(Fluent Bit)と、受け取って PostgreSQL に保存する logger(新しいサービス)、取得の API を足す。logger も `compose.yaml` と `Taskfile.yml` に足す。
- タグで指定されたイメージを、受け取ったときに digest に固定する処理を足す(レジストリへの問い合わせが要る)。
- 今の runner は API の中で Kubernetes を直接操作している(命令型)。これを reconcile に変える。
- DB のマイグレーションを、`AutoMigrate` から番号付きの SQL を順に適用するマイグレーションツールに変える(ツールは実装のときに選ぶ。候補は goose)。今の `deployments` の行は動作確認のものだけなので、新しい形へは変換せずに捨てる。
