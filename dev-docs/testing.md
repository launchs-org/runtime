# テストの方針とテストケース

最終更新: 2026-12-27 01:37 JST

各層で何をどう確かめるか。E2E テスト(検証用の k3s で確かめること)は `dev-docs/plan.md` の各段階にある。2026-12-19 時点の設計。

## 層ごとの確かめ方

| 層 | 確かめ方 | 速さ |
|---|---|---|
| model(`shared/model`) | そのまま呼ぶ | 速い |
| service | repository、cluster、レジストリを偽物(fake)にする | 速い |
| controller | `httptest` で HTTP を送り、service を偽物にする | 速い |
| cluster(manifest の組み立て) | 組み立てた manifest を、正解のファイル(golden file)と比べる | 速い |
| cluster(Kubernetes の操作) | client-go の偽物の clientset(`fake.NewSimpleClientset`)を使う | 速い |
| watcher の判断 | Kubernetes のものと時刻を渡して、判断の結果を比べる(純粋な関数にする) | 速い |
| repository | 本物の PostgreSQL | やや遅い |
| 全体 | E2E(検証用の k3s) | 遅い |

- 決まり(値の検証、状態の判断)は model と watcher の判断の関数に置き、速いテストで細かく確かめる。E2E は、つながっていることと、Kubernetes でしか分からないことに絞る。
- 時刻を使う処理(1 分続いたら `degraded`、`timeout` など)は、時計を外から渡せるようにして、テストでは決まった時刻を渡す。`time.Sleep` で待たない。
- 表の形(テーブル駆動)で書き、ケースの名前は日本語にする(例: `"name が 64 文字なら 400"`)。
- 変数名は `dev-docs/rules.md` に従う(1 文字は禁止。テストの引数は `test`)。
- `model` と `service` のパッケージは、カバレッジ 80% 以上にする(`task test` が確かめる。下回るかテストが無ければ失敗)。ルールが集まる層なので下限を設ける。controller、repository、cluster は E2E と DB のテストで確かめるので、数字は見るだけにする。
- 段階ごとに書くテストは、その段階の仕様書(`dev-docs/specs/`)の「テストケース」に写して、抜けをレビューで確かめる(`dev-docs/review.md`)。

## DB を使うテスト

- `task test` が compose の PostgreSQL を起動し、接続先を環境変数 `TEST_DATABASE_URL` で渡す。
- 最初に、migrate を適用したひな形のデータベースを1つ作り、テストごとにそこから使い捨てのデータベースを作る(`CREATE DATABASE ... TEMPLATE ...`)。テストどうしが互いのデータに触れず、毎回 migrate を流すより速いため。
- `TEST_DATABASE_URL` が無いとき(`go test` を直接動かしたとき)は、理由を出して失敗にする。飛ばすと、確かめていないことに気づかないため。DB を使わないテストだけを動かしたいときは、`go test -run` で絞る。
- 同時の要求のテストは、goroutine で2つのトランザクションを同時に走らせ、片方が待たされて正しく断られることを確かめる。

## テストケース

### model

name(Workload、Volume、ポート):
- 英小文字で始まり、英小文字・数字・`-` だけで 63 文字以内なら通る。
- 64 文字、大文字、`_`、数字で始まる、`-` で終わる、空は断る。

Workload:
- `long_running` で `count` が無い、負の数、上限を超える値は断る。0 は通る。
- `job` で `count` がある場合は断る。
- `job` への台数の変更、Spec の送信、巻き戻し、再起動は断る(`not_supported_for_job`)。
- 削除中の Workload への変更は断る(`deleting`)。

Spec:
- `image` が無ければ断る。
- ポートの name の重複、範囲外の番号(0、65536)、知らない protocol は断る。
- env の name の重複、files の path の重複、相対パスは断る。
- env と files の合計が 1MiB を超えたら断る(ちょうど 1MiB は通る)。
- resources を省くと既定値(CPU 250、メモリ 256、一時的なディスク 1024)になる。最大値を超えたら断る。
- `stop_grace_seconds` が 300 を超えたら断る。
- ヘルスチェックの `port` が ports に無い、`http` なのに `path` が無い、`command` なのにコマンドが空なら断る。
- readiness を省くと、`http` か `tcp` のポートのうち番号が一番小さいものへの TCP 接続になる(並び順で中身が変わらないようにするため)。ポートが無ければ確かめない。
- mounts の path の重複、相対パスは断る。
- `long_running` に `retries` や `timeout_seconds`、`job` に `deploy_timeout_seconds` があれば断る。
- `api_permissions` の知らない `action` は断る。

Spec の比較(同じ中身か):
- 中身が同じなら同じ。
- env、files、ports、mounts、api_permissions は、並び順だけが違っても同じ(並べ替えてから比べる)。PaaS が順番を変えて送っただけで、新しい版ができて再起動しないようにするため。
- command と args は順番に意味があるので、順番が違えば違う。
- image が同じタグでも、digest が違えば違う。
- 秘密の値は、復号した値が同じなら同じ。暗号文が違っても同じ。
- 省いた項目と、既定値を明示した項目は同じ。

状態:
- `delete_requested_at` があれば、`status` に関係なく `deleting`。
- `status` が NULL なら最初の状態(Tenant などは `creating`、`long_running` は `count` が 0 なら `stopped`、それ以外は `progressing`、`job` は `running`)。

Volume:
- 容量を減らすのは断る。同じ値は通る(何もしない)。

Route:
- host は小文字にする。path が `/` で始まらなければ断る。
- 向け先のポートが `http` でなければ断る。向け先が `job` なら断る。

Tenant:
- 上限を省いた項目に、環境変数の既定値が入る。

### 秘密の値の暗号化

- 暗号化して復号すると元に戻る。
- 同じ値を2回暗号化すると、違う暗号文になる(nonce が毎回違う)。
- 暗号文を1バイト変えると、復号に失敗する。
- 暗号文に鍵の ID が付く。知らない鍵の ID の暗号文は復号に失敗する。

### Workload の鍵

- 鍵の文字列から鍵の ID を取り出せる。形が違う文字列は 401。
- ハッシュが合わない、`revoked_at` がある、Workload が削除中なら 401。
- `api_permissions` の対象(name か `*`)と操作が合うときだけ通す。他の Tenant は 403。

### 呼び出し回数の制限

- 1 秒に 5 回、一度に 10 回までは通り、超えたら 429 で `Retry-After` が付く(時計を外から渡して確かめる)。
- 鍵ごとに別々に数える。PaaS の鍵は制限しない。

### 指定できる値の上限

- 上限ちょうどは通り、1 つ超えたら 400(`details` に項目名)。環境変数で上限を変えられる。

### service

- Workload の作成: レジストリでタグを digest にしてから保存する。レジストリに無ければ `image_not_found`、問い合わせに失敗したら `registry_unavailable`。
- Spec の送信: 中身が違えば、一番大きい版 + 1 の版を作り、同じなら版を作らずに今の版を返す。秘密でない項目が違えば、秘密の値を復号しない。
- 巻き戻し: 版が無ければ 404。Route が使っているポートが無い、Volume が無い、専有の Volume を他が使っている、のそれぞれで 409。
- Workload の鍵で、`api_permissions` を含む Spec の送信と、権限の変わる巻き戻しは 403。
- 再起動: `restart_generation` が 1 増える。版は変わらない。
- 削除: Route が向いていれば 409。それ以外は `delete_requested_at` を入れる。削除中にもう一度呼んでも、そのまま 202。
- Tenant の削除: Route や Volume があっても断らない。
- repository が返す一意制約や排他制約の違反を、正しいエラーの `code`(`name_taken`、`host_taken`、`route_conflict`)に変える。

### controller

- 鍵が無い、形が違う、知らない鍵は 401。権限が無ければ 403。`/healthz` は鍵なしで 200。
- `Content-Type` が JSON でなければ 415。本文が壊れた JSON、知らない項目は 400 で、`details` に項目の場所が入る。
- service のエラーが、正しい HTTP の番号とエラーの形(`{error: {code, message, details}}`)になる。
- 一覧で `limit` の範囲外は 400。`next_cursor` を渡すと続きが返る。
- 秘密の値が応答に入らない(`secret: true` だけ)。`image_pull_auth` の password も返さない。
- ログの `follow=true` が `text/event-stream` で、各イベントに `id` と `data` が入る。`Last-Event-ID` を渡すと、その次から返す。

### cluster(manifest の組み立て)

正解のファイル(`testdata/*.yaml`)と比べる。作り方を変えたら正解のファイルも変わるので、変更が見える(manifest のハッシュが変わり、作り方の移行の対象になることにも気づける)。

- Deployment: ラベル(`dev-docs/database.md` の表)、selector が `launchs.org/workload-id` だけ、`minReadySeconds: 10`、`progressDeadlineSeconds` を付けない、probe(種類ごと、省いたとき、ポートが無いとき、`udp` だけのとき。`command` の `$` は `$$`)、`terminationGracePeriodSeconds` が `stop_grace_seconds`、注釈の `restart_generation` と `launchs.org/manifest-hash`。
- Pod のひな形: `automountServiceAccountToken: false`、RuntimeClass(環境変数が空なら付けない)、メモリの requests と limits が同じ、CPU は requests だけ、一時的なディスクの requests と limits、イメージが digest、版の ConfigMap と Secret を参照している。
- 専有の Volume を使うときは `strategy: Recreate`、それ以外は既定のローリング更新。
- Job: `backoffLimit` が `retries`、`activeDeadlineSeconds` が `timeout_seconds`、`restartPolicy: Never`、`ttlSecondsAfterFinished` が無い。
- ConfigMap と Secret: `immutable: true`、持ち主の ownerReferences と `blockOwnerDeletion: true`、名前に版が入る。
- Service: ポートがある Workload だけ。`http` は TCP になる。
- namespace: `pod-security.kubernetes.io/enforce=baseline`、`launchs.org/tenant-id`。
- NetworkPolicy: 同じ namespace からの通信と Ingress コントローラーの namespace からの通信だけを受ける。出ていく通信は DNS、同じ namespace、インターネット(環境変数のアドレスの範囲とメタデータを除く)だけ。
- ResourceQuota: `requests.cpu` を使い、`limits.cpu` を使わない。`requests.memory`、`requests.ephemeral-storage`、`requests.storage`。
- Ingress: host、path(前方一致)、向け先の Service とポート。名前が Route の ID から作られる。
- 同じ入力からは、毎回同じ manifest とハッシュになる(map の並び順などで変わらない)。

### cluster(Kubernetes の操作)

- 新しい Workload: Deployment を `replicas: 0` で作る → ConfigMap と Secret を持ち主つきで作る → `replicas` を `count` にする、の順になる(Job は `suspend`)。
- 新しい版: ConfigMap と Secret を作ってから Deployment を置き換える。
- ConfigMap と Secret の作成で `AlreadyExists` が返ったら、作ってあるとみなして続ける。
- 置き換えは resourceVersion 付き。先に変えられていたら(Conflict)失敗を返し、上書きしない。
- 削除は Foreground。既に無ければ何もしない。
- DB に行が無く runner の印が付いたものだけを消す。印の無いものは消さない。

### watcher の判断

Deployment、Pod、Event、DB の行、今の時刻を渡し、書き戻す値(`status`、`reasons`、`ready_count`、`observed_spec_version` など)を比べる。

long_running:
- 全台が新しい版で準備できていれば `running`、`observed_spec_version` が今の版になる。
- 更新中は `progressing`。古い版が動いていても `observed_spec_version` は前の版のまま。
- 反映の途中の時間(`unready_since` から)が `deploy_timeout_seconds` を過ぎたら `degraded`(1 秒前は `progressing`、ちょうどで `degraded`)。30 秒より短い値は 30 秒とみなす。
- 新しい版の Pod に `InvalidImageName`、`CreateContainerConfigError`、`OOMKilled` が出たら、時間切れの前でも `degraded`。`ImagePullBackOff` では `degraded` にせず、`reasons` に入れるだけ。
- 作っている途中(DB の `count` が 1 以上で Deployment が `replicas: 0`)は `progressing`。`CreateContainerConfigError` でも `degraded` にしない。
- `count` が 0 で Pod が無ければ `stopped`。
- 反映が終わった後に `ready_count < count` になったら `unready_since` を入れる。1 分未満なら `running` のまま、1 分を過ぎたら `degraded`。直ったら `running` に戻り、`unready_since` を消す。
- 上限超過(Deployment の条件 `ReplicaFailure` の `FailedCreate` で、文に `exceeded quota` がある)は `quota_exceeded` として `reasons` に入る。Event は読まない(段階 5 で要るかを決める)。
- 反映の途中か後かは `settled_generation` だけで決める。watcher が再起動しても測り直さず、同じ判断になる。
- 再起動の途中(古い注釈の Pod が準備できている)は `running` にしない。
- 古い版の Pod の理由は、反映の途中は入れない。過去の `OOMKilled`(足りなくなる 60 秒前より古い)では失敗にしない。`degraded` の間に理由が見つからない回は、前の理由を引き継ぐ。
- 反映の後に、使える数(準備ができて 10 秒続いたもの)が 60 秒足りなければ `degraded`(59 秒は `running`、ちょうどで `degraded`)。
- 理由の文は決まった日本語だけで、Kubernetes の文は入らない。
- Instance ごとに違う理由が出ていれば、`reasons` にすべて入り、大事な順に並ぶ。同じ理由は1つにまとめる。

job:
- 成功の条件なら `succeeded`、`exit_code` と `finished_at` が入る。
- やり直しが尽きたら `failed`。`activeDeadlineSeconds` を超えたら `failed`。
- 結果を記録済みの job は、もう一度記録しない。

削除と鍵:
- 削除中の行で、Kubernetes のもの(Deployment、namespace など)が無ければ、行を消す。読めなかったときは行を残す。
- 今の版でなく、その版の Pod が無い鍵は使えなくする。Pod が残っている間は使えるまま。

### repository(本物の PostgreSQL)

- Workload、Volume の name は Tenant の中で一意。削除中の行と同じ name も断る。別の Tenant なら同じ name でよい。
- Tenant の name は重複してよい。
- 1つの host を2つの Tenant が使えない(排他制約)。同じ Tenant なら別の path で使える。同じ host と path は断る。
- 2つの Tenant が同時に同じ host の Route を作ると、片方だけが通る。
- Tenant の行を消すと、中の Workload、Spec、Volume、Route、鍵が全部消える(Route が Workload を指していても断られない)。
- Workload と、その Spec v1 を同じトランザクションで作れる(Spec への外部キーが後で確かめられる)。存在しない版を `spec_version` に入れると、コミットで断られる。
- Workload の数の上限ぎりぎりで2つを同時に作ると、片方が待たされて断られる。終わった job は数えない。
- 専有の Volume を2つの Workload が同時にマウントしようとすると、片方が断られる。
- 「Volume をマウントしている Workload」に、古い版だけで使っている Workload と、終わった job が入らない。
- 一覧の cursor で区切ったとき、抜けも重複も無い(同じ時刻の行があっても)。
- ログ: 日ごとのパーティションに入る。パーティションの無い日の行は、作ってから入る(logger が先の日の分を作っている)。古いパーティションを捨てると、その日の行だけが消える。
- ログの追尾: コミットの順番が `id` の順番とずれても、トランザクションの番号(`xid`)と `id` の順に、動いているトランザクションより前のものだけを読むので、取りこぼさず、重複もしない(7b)。
- 列を書くサービスの決まり: runner の repository が watcher の列(`status` など)を UPDATE しないこと、watcher の repository が runner の列を UPDATE しないことを、発行する SQL で確かめる。

### レジストリ(digest への固定)

偽物のレジストリ(`httptest`)で確かめる。
- タグから digest を取り出す。digest で指定されていれば、問い合わせずにそのまま使う。
- 無いイメージやタグは `image_not_found`。
- 認証のトークンを要求するレジストリ(Docker Hub の形)で、トークンを取ってから問い合わせる。
- 時間切れや 5xx は `registry_unavailable`。
- `docker.io` の省略形(`nginx`、`library/nginx`)を正しく補う。
- `image_pull_auth`: 認証して問い合わせられる。認証の誤りは `image_not_found`。認証情報を平文で送らない(名前から http と判断される localhost と内部のアドレスのレジストリは除く。`REGISTRY_ALLOWED_CIDRS` で許した宛先だけにつながる)。

### 監視(OTel)

- 送り先(`OTEL_EXPORTER_OTLP_ENDPOINT`)が無ければ OTLP では送らず、ログは標準出力の JSON だけになる。
- API の呼び出しでトレースができ、DB と Kubernetes への問い合わせが中の区間になる(テスト用の記録先に送って確かめる)。
- ログにトレースの ID が入る。
- 秘密の値が、ログにもトレースの属性にも入らない。
- メトリクスのラベルに Tenant や Workload の ID が入らない。

### logger

- Fluent Bit から届いた形を読み、Pod のラベルから Tenant、Workload、版を取り出す。
- 実行基盤のラベルが無いログ(他の namespace のもの)は捨てる。
- 長すぎる行は上限で切る。
- 送り元の鍵が違えば 401。
- まとめて書き込む(1件ずつ INSERT しない)。

### migrate

- 2回動かしても、2回目は何もしない。
- Kubernetes のバージョンが範囲の外なら失敗する(範囲の端のバージョンは通る)。
- `cluster` テーブルが空なら、クラスタの ID を記録する。違う ID が入っていれば止まる。
- manifest のハッシュが同じものは置き換えない。違うものだけを置き換える。

### 品質の仕組み(hooks)

hooks が壊れると、実クラスタへの kubectl や main への push を黙って通してしまうので、hooks にもテストを書く。Python の `unittest` で書き、`task check` で動かす。コマンドを実際には流さず、hook に「このコマンドを実行しようとしている」という入力を渡して、断るか通すかを見る。

**危ない操作を断る hook(`guard_bash.py`)**

コマンドは shell の書き方どおりに読む(引用符の中の `|` や `;` で切らない、`bash -c "..."` の中も見る)。

| 場面 | 断る | 通す |
|---|---|---|
| kubectl(helm も同じ) | `kubectl get pods`、`KUBECONFIG=~/.kube/config kubectl ...`、`sudo kubectl ...`、`/usr/local/bin/kubectl ...`、`cd x && kubectl ...`、`echo $(kubectl ...)`、`bash -c "kubectl ..."`、`env kubectl ...`、`helm list`、`kubectl --context <ほかの名前> ...` | `kubectl --kubeconfig .k3s/kubeconfig.host ...`、`KUBECONFIG=.k3s/kubeconfig.host kubectl ...`、`kubectl --context admin@home-cluster ...`(検証用の Talos)、`docker compose exec -T k3s kubectl ...`、`task k3s:kubectl -- ...`、`grep -rn kubectl dev-docs`、ヒアドキュメントや引用符の中の文に kubectl が出てくるだけのもの |
| 確認を飛ばす | `git commit --no-verify`、`git commit -n -m x`、`git commit -nm x`、`git push --no-verify`、`git merge --no-verify`、`git config core.hooksPath /dev/null`、`git config --unset core.hooksPath`、`git -c core.hooksPath=/dev/null commit ...` | `git config core.hooksPath .githooks`、`git commit -m "-n の扱いを直す"`(引用符の中の `-n`)、`git commit -am x` |
| force push | `git push --force`、`git push -f`、`git push -uf origin x`、`git push --force-with-lease`、`git push origin +x` | `git push -u origin dev/quality` |
| main への push | `git push origin main`、`git push origin HEAD:main`、`git push origin x:refs/heads/main`、`git push origin :main`(消す)、`git push --all`、`git push --mirror`、main の上での `git push`、`git push origin`、`git push origin HEAD` | ブランチの上での `git push`、`git push origin dev/maintenance`(名前に main を含むだけ) |
| main の上での変更 | `git commit`、`git merge`、`git rebase`、`git cherry-pick`、`git revert`、`git -C <main のリポジトリ> commit` | main の上での `git status`、`git pull`、`git log main`、`git switch -c dev/commit-tools`(名前に commit を含むだけ)、ブランチの上での `git commit` |
| 入れてはいけないファイル | `git add -f x`、`git add --force x`、`git add -fA`、`git add .k3s/kubeconfig`、`git add .env`、`git add .env.local`、`git add .tools/bin/x`、`git add path/kubeconfig` | `git add dev-docs/review.md`、`git add -A` |
| 読めないコマンド | 引用符が閉じていないなど shell として読めないときも、ざっくり切って同じ確認をする(読めないから全部通す、にはしない) | — |

**編集の後の hook(`after_edit.py`)**

| 場面 | 期待 |
|---|---|
| Go 以外のファイル、リポジトリの外のファイル、消えたファイル | 何もしない(終了コード 0) |
| 字下げの崩れた Go のファイル | 整形して書き換え、終了コード 0 |
| 1文字の名前、`fmt.Println` のある Go のファイル | 終了コード 2。stderr に tools/checks と golangci-lint の指摘が入る |
| 道具(`.tools/bin`)が無い | 終了コード 2。`task tools:install` を案内する |

**git の hooks(`.githooks`)**

使い捨ての git のリポジトリと、偽物の `task`(呼ばれたことを記録する)で確かめる。

| hook | 断る | 通す |
|---|---|---|
| pre-commit | main と master の上でのコミット。偽物の `task` が失敗したとき | ブランチの上で、`task check:commit` が呼ばれて通ったとき |
| pre-merge-commit | main の上でのマージ(マージのコミットを作るもの) | ブランチの上でのマージ |
| pre-push | `main`、`master`、`x:main` への push | ブランチへの push |

- main の上での早送りのマージ(マージのコミットを作らないもの)は、git が hook を呼ばないので git の hooks では止まらない。Claude の操作は `guard_bash.py`、人の操作は pre-push と GitHub のブランチの保護が止める。この前提もテストに書き、知らないうちに変わらないようにする。

**終わるときと開始時の hook(`stop_check.py`、`session_start.py`)**

使い捨ての git のリポジトリで確かめる。

| hook | 場面 | 期待 |
|---|---|---|
| stop_check | 変わったファイルが無い。Go 以外のファイルだけ変わった | 続けさせない |
| stop_check | Go のファイルが変わっていて、`task check` を通した印(`.tools/last-check-ok`)が無い、または変えた後より古い | 続けさせる(理由に変えたファイル名が入る) |
| stop_check | 印が変えた後より新しい。続けさせた後にもう一度止まったとき(`stop_hook_active`) | 続けさせない(無限に続けない) |
| stop_check | 承認前の仕様書(「ブランチ:」が今のブランチ)があり、サービスの `src/` が変わっている | 続けさせる。承認済み、完了、別のブランチの仕様書、`src/` の変更が無いときは続けさせない |
| session_start | 道具、git の hooks が入っていない。main の上にいる。承認待ちの仕様書がある | それぞれを知らせる(承認済みの仕様書は出さない) |

**API の文書の hook(`api_docs_reminder.py`)**

| 場面 | 期待 |
|---|---|
| runner の controller(テストでないもの)を編集し、`openapi.yaml` と `api.http` が両方変わっていない | 両方を名指しで知らせる |
| 片方だけ変わっている | 変わっていないほうだけ知らせる |
| 両方変わっている。テストのファイル、他のパッケージ、他のサービスの controller | 何も知らせない |

**サービスを足す(`tools/service_new.py`)**

| 場面 | 期待 |
|---|---|
| `logger` を足す | `services.txt`、compose、Taskfile、`architecture.md` に足され、`tools/checks` の指摘に `logger` が出ない。`go.mod` のモジュール名が置き換わっている |
| 既にある名前、不正な名前、引数が無い | 作らずに失敗する |

**lint の設定(`tools/test_lint_rules.py`)**

使い捨てのモジュールに、決まりを破るコードを置き、本物の golangci-lint が狙った linter で止めることを見る。

| 場面 | 期待 |
|---|---|
| グローバルな変数、`init()` | gochecknoglobals、gochecknoinits が止める。`Err...` の変数と定数は通る |
| `time.Now` | forbidigo が止める。`main.go` では通る |
| 61 行の関数、複雑度 16、引数 6 個 | funlen、gocyclo、revive(argument-limit)が止める。50 行、複雑度 11 は通る |
| Kubernetes の `Patch`、GORM の `Save` | forbidigo が止める |
| モックのライブラリ、別のサービスの import | depguard が止める |

