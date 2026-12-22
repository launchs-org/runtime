# 段階 3: デプロイと状態の判断

- 状態: 承認済み(2026-12-22。利用者から、仕様の確認を含めて任されたので、Claude が決めた。決めた点は「決めること」にある)
- ブランチ: `runner/deploy`(3a: デプロイと巻き戻し)、続けて `watcher/judge`(3b: ヘルスチェック、再起動、状態の判断)
- 元の計画: `dev-docs/plan.md` の段階 3

## 目的

動いている Workload の中身を差し替え(デプロイ)、戻し(巻き戻し)、入れ替え(再起動)られるようにする。うまくいったか、失敗したか、なぜかを、`status` と `reasons` で PaaS に返す。

## 決めること

| 問い | 決めたこと |
|---|---|
| PR の分け方 | 3a はデプロイと巻き戻し(段階 2 の判断のまま、つながって動く)。`minReadySeconds: 10` も 3a に入れる(無いと、すぐ落ちる版のデプロイで、古い版まで止まるため)。3b はヘルスチェック、再起動、状態の判断。ヘルスチェックと再起動は、反映と判断ができる 3b で初めて API でも受け付ける。先に受け付けると、効いていないのに成功を返すため |
| 新しい版の番号 | これまでの一番大きい版 + 1。巻き戻した後のデプロイでも、番号を使い回さない |
| 何と比べるか | 今の版(`spec_version`)とだけ比べる。1つ前の版と同じ中身でも、今の版と違えば新しい版を作る |
| 同じ中身のとき | 何も書かない。`generation` も増やさず、今の Workload を 202 で返す。タグの書き方だけが違って digest が同じなら、同じ中身とみなす |
| 今の版の秘密の値を復号できないとき | 違う中身とみなして新しい版を作り、警告をログに出す。鍵を失ったときに、デプロイし直して復旧できるようにするため |
| 比べる場所 | レジストリへの問い合わせはトランザクションの外、比較と書き込みは Tenant(`FOR SHARE`)→ Workload(`FOR UPDATE`)をロックした1つのトランザクションの中 |
| 巻き戻し | 版が無ければ 404。今の版を指したら何もせず 202。戻した先の中身は確かめ直さない(ポートの Route、Volume の確認は段階 5 と 6 で足す) |
| 再起動 | `restart_generation` を 1 増やす。`count` が 0 でも増やす |
| `generation` | デプロイ、巻き戻し、再起動で 1 増やす。何も変わらないときは増やさない |
| 反映が終わったことの判断 | Pod のひな形の版と再起動の回数(注釈 `launchs.org/restart-generation`)が DB の行と同じで、全台が使える状態。版が同じ再起動でも、入れ替わる前に `running` と言わないため |
| 反映の途中か、終わった後か | 列 `settled_generation`(watcher が書く)を足す。全台そろって `running` か `stopped` にしたときの `generation` を入れる。`generation` と違えば反映の途中、同じなら終わった後。`degraded` の行でも、どちらかが DB だけで決まるようにするため |
| `unready_since` の意味 | 「今のあるべき状態になっていない時間の始まり」にそろえる(`database.md` の説明も直す)。`generation` が変わったのを初めて見たとき、終わった後に足りなくなったとき、または、反映の途中なのに NULL のとき(列を足す前からある行、Tenant の用意を待っていた行)に、今の時刻を入れる。`running` で足りている間と `stopped` の間は NULL |
| `deploy_timeout_seconds` の測り方 | watcher が測る。反映の途中のまま `unready_since` から `deploy_timeout_seconds` を過ぎたら `degraded`(`deploy_timeout`)。Tenant が `ready` になるまでは測り始めない(測り始めが入った後は、Tenant が一時的に `creating` になっても測り続ける)。`count` が 0 の止める途中は、時間切れも理由による失敗も見ない(`progressing`、理由は空)。今の版の全台が Ready になってから 20 秒(続くのを待つ 10 秒と、Deployment の数に出るまでの遅れの余裕 10 秒)の間は、時間切れにしない(すでに `degraded` なら取り下げず、`deploy_timeout` も残す。理由の無い `degraded` にしないため)。一度 `degraded` にしたら、全台が使えるようになるか `generation` が変わるまで `degraded` のまま(待っても直らない理由は、別の理由が見つかった回でも残す)。Kubernetes の `progressDeadlineSeconds` は使わない(1台進むたびに測り直すのと、台数の変更では働かないため) |
| `deploy_timeout_seconds` の下限 | 30 秒。10 秒続けて準備できてから成功とみなす(`minReadySeconds: 10`)ことに、イメージの取得、起動、反映と確認の間隔が加わるため。1台ずつ入れ替わるときは台数の分だけ長くかかるので、目安を `openapi.yaml` に書く。`MAX_DEPLOY_TIMEOUT_SECONDS` が 30 より小さければ runner は起動しない。30 秒より短い、前に作られた版は、watcher が 30 秒とみなす |
| 反映が終わった後に足りなくなったとき | 使える数(準備できて 10 秒続いた Instance の数)が `count` より少ないことを「足りない」とする。`running` のまま `unready_since` を入れ、60 秒続いたら `degraded`。`count` に戻れば `running` に戻し、`unready_since` を消す。実行基盤の更新などで、あるべき状態は同じまま入れ替えが起きている間(古いひな形の Instance が残っている = 全体の数が更新済みの数より多い、または controller が最新の世代を見ていない。作れない問題 `ReplicaFailure` が出ているときと、Deployment が無いときを除く)は、60 秒と `deploy_timeout_seconds` の長い方を使う。全台が Ready で 10 秒たっていないだけのときは、今の状態を保つ |
| 時間切れを待たずに失敗にする理由 | 反映の途中で、新しい Instance(版と再起動の回数が今のもの)のうち、**準備が 10 秒続いていない**ものに、`InvalidImageName`、`CreateContainerConfigError`(ノードに置かれてから 10 秒たっても続くもの。作った直後は、kubelet が ConfigMap をまだ読めずに一時的に出ることがある)、`OOMKilled` が出たとき。`OOMKilled` は、`unready_since` の 60 秒前より後の終了だけを見る(台数を変えただけのときに、昔の記録で失敗にしないため。60 秒は、watcher が気づくまでの遅れの余裕)。反映が終わった後の `OOMKilled` は、まず作り直しを待つ(60 秒の決まり)。隔離したランタイムでは `OOMKilled` と出ないことがあり、そのときは時間切れで `degraded` になる |
| `degraded` からの戻り | 全台が使える状態になったら `running`。新しい変更を受け付けたら `progressing` から測り直す |
| `reasons` に入れるとき | 足りていない間だけ。足りていれば空。反映の途中は新しい Instance の理由、終わった後はすべての Instance の理由を、`code` ごとに1つにまとめる。どちらも、準備が 10 秒続いていないものと、`unready_since` の 60 秒前より後に終わったものだけを見る。`degraded` の間に理由が1つも見つからない回は、DB にある前の理由をそのまま残す(付いたり消えたりしないように) |
| Kubernetes の理由と `code` | `InvalidImageName` → `invalid_image_name`。`CreateContainerConfigError` → `create_container_config_error`。終了の理由 `OOMKilled` → `oom_killed`(終了コード 137 で理由が `Error` のときも、そのコンテナに liveness が付いておらず、Pod が消えている途中でも、追い出しやノードの停止で終わったのでもなければ `oom_killed`。ランタイムによっては、検証用の環境や gVisor で、メモリ不足の kill を `OOMKilled` と報告しないため。liveness が付いているときの 137 は、確認の失敗で止められたのと区別できないので `crash_loop`)。`ErrImagePull`、`ImagePullBackOff` → `image_pull_failed`。`CrashLoopBackOff`、`CreateContainerError`、`RunContainerError`、`StartError`、`ContainerCannotRun`、`OOMKilled` 以外の終了 → `crash_loop`。Deployment の条件 `ReplicaFailure` の `FailedCreate` は、文に `exceeded quota` があれば `quota_exceeded`、無ければ `create_failed`(`FailedDelete` は見ない)。Pod の条件 `PodScheduled` が False で `Unschedulable` → `unschedulable`。Pod の `reason` が `Evicted` → `evicted`。どれでもないものは入れない |
| 追い出された Pod の読み方 | 普段の一覧からは終わった Pod を除いているので、足りていない間だけ、`Failed` の Pod を 50 件まで別に読む。それより多く残っていると見つからないことがあり、そのときは `instances_unavailable` か `deploy_timeout` だけになる |
| `reasons` の順番 | `invalid_image_name`、`create_container_config_error`、`oom_killed`、`quota_exceeded`、`unschedulable`、`create_failed`、`evicted`、`image_pull_failed`、`crash_loop`、`readiness_failed`、`deploy_timeout`、`instances_unavailable` |
| 足す `code` | `create_failed`(Instance を作れない。上限超過以外)、`evicted`(一時的なディスクの超過などで追い出された)、`instances_unavailable`(反映の後、足りない状態が 60 秒続いた)。`openapi.yaml` に足す |
| 理由の見つけ方 | 上限超過と作成の失敗は、Deployment の条件 `ReplicaFailure`。空きノードが無いのは、Pod の条件 `PodScheduled`。段階 3 では Event を読まない(保存期間が短く、数が多く、同じことが条件から分かる)。ボリュームのマウントの失敗は Event にしか出ないので、`rbac.md` の events を残すかは段階 5 で決める |
| `readiness_failed` | コンテナが動き始めてから、30 秒と `initial_delay_seconds + period_seconds × failure_threshold` の長い方を過ぎても準備できていないとき。起動の途中を失敗のように見せないため |
| 理由の文 | 決まった日本語だけ。Kubernetes の自由文は入れない(環境の情報が混ざることと、毎回変わる文で DB に書き続けることを避けるため) |
| 古い watcher の上書き | 段階 2 の決まり(`observed_generation` が NULL か、書く値以下のときだけ書く)のまま |
| ヘルスチェックの項目 | `openapi.yaml` の `Probe`。`http` は `port` と `path`(`/` で始まる)、`tcp` は `port`、`command` は `command` が必須で、その種類で使わない項目は 400。`port` は同じ Spec の `http` か `tcp` のポートの name |
| ヘルスチェックの省略 | `health_check` の `null` と `{}` は省略と同じ。`readiness` と `liveness` は片方だけでもよく、無い方は省略の扱い |
| ヘルスチェックの上限 | `path` は 2048 バイトまで、`path` と `command` の NUL は 400。`path` は `//` で始められない(kubelet が URL として読むと、別のパスを確かめるため)。`command` は、個数も command と args の上限(1000 個)に足して数える。readiness の `initial_delay_seconds + 10` が `deploy_timeout_seconds` 以上なら、必ず失敗するので 400。`initial_delay_seconds` は 0〜3600、`period_seconds` は 1〜3600、`timeout_seconds` は 1〜3600、`failure_threshold` は 1〜1000。`command` の大きさは command と args の合計に足して数える |
| ヘルスチェックの `command` の `$` | command と args と同じく `$$` にして渡す(kubelet が `$(NAME)` を展開するため) |
| readiness を省いたとき | DB には省いたまま保存し、manifest を作るときに、**番号が一番小さい** `http` か `tcp` のポートへの TCP 接続にする。応答でも省いたままにする。「最初のポート」にすると、ポートの並び順だけで中身が変わってしまい、並び順を比べない決まりと合わないため(`concepts.md` と `openapi.yaml` も直す)。比べるときは、実際に使う確認どうしを比べる |
| ポートの変わるデプロイ | 入れ替えの途中と、失敗したときも、古い版に届き続けるようにする。(1) コンテナのポートに、通信の種類と番号から作った名前を付ける(TCP の 80 なら `t80`、UDP の 53 なら `u53`)。Service のポートの名前と `targetPort` もこの名前にする(段階 2 の「Service のポートに name を付け、`targetPort` は番号」を変える)。その番号を持つ Instance にだけ通信が流れ、ポートの name を変えただけでは何も変わらない。(2) 最後に入れ替えが終わった版のポートを、Deployment の注釈 `launchs.org/serving-ports` に持つ。**入れ替えが終わったのを見た回に**、その版のポートに書き換える(注釈だけの更新。1つの版につき1回)。新しい中身に置き換えるときは、終わっていれば今の版のポートを、終わっていなければ前の注釈を引き継ぐ。置き換えるときにだけ書くと、終わった後に Instance が1つ再起動しただけの間に次のデプロイが来たとき、動いている版のポートを忘れるため。(3) 入れ替えが終わるまで、Service のポートは「新しい版のもの + 注釈のもの」、終わったら新しい版のものだけにする。今の Service からは読み取らない(手で消されたり変えられたり、失敗が続いたりしても、動いている版のポートを忘れないように)。どちらも 50 個までなので、Kubernetes の上限の 100 個に収まる。(4) ポートが無くなったときの Service の削除も、終わってから行う |
| 入れ替えが終わったことの見方(reconciler) | Deployment の controller が最新の世代を見ていて、ひな形が今の版で、更新済み、使える、全体の数がすべて `count`。Service の切り替えと、ConfigMap と Secret の作り直しを試すかの判断に使う(「使える台数が足りないか」では、古い版の Instance が数に入り、新しい版の設定が消えたことに気づけない) |
| 0 台から増やすとき | 台数を増やす前に、必ず ConfigMap と Secret を作る(0 台の間は作っていないため)。作れなければ、台数を増やさない |
| 版ごとの ConfigMap と Secret の名前 | 段階 2 の名前に、版、作った時刻、env、files(暗号文のまま)の SHA-256 の先頭 8 文字を足す。ほかの項目は入れない(後の段階で項目を足しただけで、全 Workload の名前が変わり、一斉に再起動するのを避けるため)。DB を古いバックアップから戻すと、同じ版の番号が違う中身で使われることがあり、残っている古いものを取り違えるため。秘密の値の平文から作ると、名前から推測されるので使わない |
| 置き換える直前の確認 | reconciler は、Deployment を置き換える直前に、DB の `generation` が、判断に使った行と同じことを確かめ、違えばこの回はやめる。一覧を読んだ後に巻き戻されると、捨てた版に一度置き換わってしまうため |
| `stopped` の判断 | Deployment があれば、ひな形が今の版であることも条件にする(0 台のままデプロイしたとき、反映していない版を反映済みと言わないため) |
| 一番大きい版 | 後の段階で古い版を片付けるときも、一番大きい版の行は消さない(番号が使い回されないように) |
| 古い版の ConfigMap と Secret | 残す(片付けは段階 9)。巻き戻すときは、無ければ作り直される |
| `strategy` | 既定のローリング更新のまま(専有の Volume の Recreate は段階 5) |

## 作るもの

### 3a: デプロイと巻き戻し

| 層 | ファイル | 中身 |
|---|---|---|
| runner model | `runner/src/model` の spec_compare.go、workload.go ほか | Spec の比較(並び順を無視するものとしないもの)、`Deploy`、`Rollback` |
| runner service | `runner/src/service` の deploy.go、rollback.go | 手順。秘密の値の復号は service が持つ |
| runner repository | `runner/src/repository` | 新しい版の挿入と切り替えを1つのトランザクションで行う |
| runner controller | `runner/src/controller` | `POST /specs`、`POST /rollback` |
| reconciler | `reconciler/src/cluster` | Service の削除、ポートの名前 |
| E2E、ドキュメント | `e2e`、`openapi.yaml`、`api.http`、`architecture.md`、`memory.md` | |

### 3b: ヘルスチェック、再起動、状態の判断

| 層 | ファイル | 中身 |
|---|---|---|
| migrate | `migrate/migration` の 00004 の SQL | `settled_generation` |
| runner | `runner/src` | ヘルスチェックの値、`POST /restart`、`deploy_timeout_seconds` の下限 |
| reconciler | `reconciler/src` の repository、model、cluster | probe、`minReadySeconds`、`launchs.org/restart-generation` |
| watcher | `watcher/src` の model、service、repository、cluster、wire | 状態の判断、理由、`unready_since`、時計 |
| E2E | `e2e` | 下の E2E |
| ドキュメント | `openapi.yaml`、`concepts.md`、`testing.md`、`database.md`、`plan.md` ほか | この表の決定に合わせて直す(`progressDeadlineSeconds`、Event、「最初のポート」、段階 3 の E2E の一部を単体に移すこと) |

## 受け入れ条件

### 3a

- [x] (単体)`dev-docs/testing.md` の「Spec の比較」がすべて通る(ヘルスチェックを除く)
- [x] (DB)デプロイ、巻き戻し、台数の変更、削除が同時に来ても、版が重複せず、どの変更も消えない
- [x] (DB)同じ中身の送り直しでは、行が1つも変わらない(`updated_at` も)
- [x] 秘密の値が、比較の途中のログやエラーに出ない
- [x] (E2E)中身を変えて送ると版が増え、`observed_spec_version` が追いついて `running` になり、新しい中身が届く
- [x] (E2E)同じ中身(秘密の値を含む)を送り直しても、版が増えず、Pod が入れ替わらない
- [x] (E2E)巻き戻すと前の版の中身で動く。版は増えない。その後のデプロイは、一番大きい版 + 1 になる
- [x] (E2E)ポートを無くすと(入れ替えの後に)Service が消え、足すと作られ、番号を変えると新しい番号で届く
- [x] (E2E)すぐ落ちる版をデプロイしても、古い版の Pod が動き続ける(`minReadySeconds`)
- [x] (E2E)起動に失敗する版で、ポートの name、番号、有無を変えても、古い版に、古い番号で届き続ける
- [x] `task check` と `task e2e` が通る

### 3b

- [x] (単体)ヘルスチェックの値の決まりと、状態の判断が、上の表のとおり
- [x] (E2E)再起動すると Pod がすべて入れ替わる。版は増えない。入れ替わる前に `running` にならない
- [x] (E2E)すぐ落ちる中身は `crash_loop` が付き、時間切れで `degraded`。古い版の Pod は動き続け、届き続ける
- [ ] (E2E)メモリを使い切る中身は、時間切れを待たずに `degraded`(`oom_killed`)(未確認: 検証用の k3s の runtime が `OOMKilled` でなく `Error` / 137 と報告し、E2E が落ちる。単体テストでは理由の対応と、時間切れを待たない判断を確かめた)
- [x] (E2E)取れないイメージは `image_pull_failed` が付き、時間切れで `degraded`
- [x] (E2E)readiness が通らないと `running` にならない。liveness が失敗すると再起動される
- [x] (E2E)上限を超える台数にすると `degraded`(`quota_exceeded`)。戻すと `running`
- [x] (E2E)`degraded` の後に正しい中身を送ると `running` に戻る
- [ ] `task check` と `task e2e` が通る

反映の後の「60 秒続いたら `degraded`」と、違う理由が並ぶことは、時計を渡す単体テストで確かめる(E2E で Pod を消し続けると不安定になるため)。

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 比較: 同じ、env・files・ports の順番だけ違う、command と args の順番が違う、digest が違う、タグだけ違う、秘密の値(同じ / 違う)、`secret` の印だけ違う、既定値の明示、ヘルスチェックの省略と明示 | `testing.md` の「Spec の比較」、決めること | 単体 |
| 復号できない今の版 → 新しい版と警告。警告に値が出ない | 決めること | 単体 |
| Probe: 種類ごとの必須と余分、無いポート、`udp` のポート、範囲の端 | 決めること | 単体 |
| 版の番号: 巻き戻しの後のデプロイ。無い版への巻き戻しは 404、今の版へは変わらない | 決めること | 単体、DB |
| 削除中の Workload と Tenant への3つの操作は 409 | `openapi.yaml` | 単体、DB |
| 同時のデプロイ2つ(違う中身 / 同じ中身)、デプロイと台数の変更、デプロイと削除 | `database.md` の「同時の要求の扱い」 | DB(ロックの待ちを確かめる) |
| 判断: `testing.md` の「watcher の判断」の long_running のすべて、時間切れの 1 秒前とちょうど、60 秒の 1 秒前とちょうど、generation が変わったときの測り直し、`degraded` からの戻り、watcher が再起動しても測り直さない | 決めること | 単体(時計を渡す) |
| 再起動の途中(古い注釈の Pod が準備できている)は `running` にしない | 決めること | 単体 |
| 理由: 種類ごと、複数の並び、まとめ、古い版の Pod の理由を反映中は入れない、自由文が出ない | 決めること | 単体 |
| manifest: probe の種類ごと、省いたとき、ポートが無いとき、`udp` だけのとき | `testing.md` の「cluster」 | 単体(golden) |
| watcher は自分の列だけを1回の UPDATE で書く | `database.md` | DB |

## やらないこと

- `job`(段階 4)、Volume と Route の確認(段階 5、6)、権限の確認(段階 8)、古い版の片付け(段階 9)。
- 失敗したときの自動の巻き戻し(PaaS が決める。`concepts.md`)。

## リスクと注意

- **古い版の ConfigMap と Secret が、クラスタに上限なく溜まる。** 1つの版が最大 1MiB なので、デプロイを繰り返すと、1つの Tenant がクラスタの保存先を使い切り、全体を止められる。DB にも同じだけ溜まる。**利用者に公開する前に、段階 9 の片付けか、版の数の上限が要る。**
- 入れ替えの途中は、`generation` が変わるたびに時間を測り直す。失敗しているデプロイの途中に、`deploy_timeout_seconds` より短い間隔で台数を変え続けると、`degraded` にならない。
- 同じ名前の、持ち主の違う Deployment があると、watcher は状態を書かず、`progressing` のまま人の対応を待つ(ログに失敗が出る)。
- 復号できない版への巻き戻しは、設定を作れないので反映されず、古い版が動き続ける。
- 段階 2 で作った Workload のコンテナには、ポートの名前が無いので、実行基盤を段階 3 に上げてから入れ替わるまでの間、届かなくなる(まだ公開前なので、受け入れる)。
- 続けてデプロイしたとき、入れ替えが終わらなかった途中の版だけが持つポートは、次のデプロイで届かなくなる(最後に終わった版のポートは残る)。
- `minReadySeconds` と probe を足すと manifest のハッシュが変わり、段階 2 で作った Workload はローリング更新になる(まだ公開前なので、そのままにする)。
- `minReadySeconds: 10` で、E2E の「`running` を待つ」が毎回 10 秒延びる。`t.Parallel()` で並べる。
- 止めている途中の Pod も上限(ResourceQuota)に数えられる。上限ぎりぎりの Tenant で `stop_grace_seconds` が長いと、古い Pod が消えるのを待つ間に時間切れになることがある(`openapi.yaml` に書く)。
- 上限超過は、Deployment の条件の文に `exceeded quota` があるかで見分ける(Kubernetes が理由の種類を分けて返さないため)。Kubernetes を上げるときは、E2E で確かめる。
- 秘密の値を誤って `secret: false` で送ると、直した後も、古い版(`GET /specs/{version}`)から平文が読める。値を入れ替えて、Workload を作り直す(`dev-docs/operations.md` に書く)。
