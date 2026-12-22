# 段階 7: ログ

- 状態: 承認済み(2026-12-22。利用者から、仕様の確認を含めて任されたので、Claude が決めた。決めた点は「決めること」にある)
- ブランチ: `logger/ingest`(7a: 集めて保存する)、続けて `runner/logs`(7b: 取得の API)
- 元の計画: `dev-docs/plan.md` の段階 7。段階 3 から 6 とぶつかる所が少ないので、並行して先に作る

## 目的

Workload の標準出力と標準エラーを集めて保存し、API で取れるようにする。止めた、または消した Workload のログも、保存期間の間は残す。

## 決めること

| 問い | 決めたこと |
|---|---|
| 流れ | 各ノードの Fluent Bit が `/var/log/containers` を読み、Pod のラベルを付けて、logger の `POST /ingest` に JSON の配列で送る。logger が DB に書いてから 200 を返す |
| 受け取りの鍵 | `LOGGER_INGEST_KEY`(32 文字以上、必須)。`Authorization: Bearer`。ハッシュにして一定時間で比べる(runner の PaaS の鍵と同じ形。共通の部分は `shared` に移す) |
| 受け取るもの | ラベル `app.kubernetes.io/managed-by=runner`、`launchs.org/tenant-id`、`launchs.org/workload-id`、`launchs.org/spec-version` がそろい、ID が UUID のもの。それ以外は捨てて、数をメトリクスに出す |
| 応答の番号 | 書けたら 200。鍵が違えば 401。本文が読めなければ 400(送り直しても直らないので、Fluent Bit が捨ててよいもの)。DB に書けなければ 503(送り直してもらう)。本文の上限は 16MiB で、超えたら 413 |
| 重複 | DB に書いた後で応答が届かないと、Fluent Bit が送り直して同じ行が2回入ることがある。受け入れる(行に一意の印が無く、同じ内容の行は正当に何度も出るため) |
| 時刻 | コンテナランタイムが付けた時刻。マイクロ秒まで。1 日より先の時刻と読めない時刻は、受け取った時刻にする。保存期間より古いものは捨てる |
| 長い行 | ランタイムが分けた行(16KiB ごと)は、Fluent Bit が1行に戻す。`LOG_MAX_LINE_BYTES`(既定 65536)を超えたら、UTF-8 の文字の途中で切らずに切り、末尾に `…(切り詰めました)` を付ける |
| 使えない文字 | NUL は取り除く(PostgreSQL の text に入らない)。壊れた UTF-8 は置き換え文字にする |
| テーブル | `dev-docs/database.md` の `logs` に、列 `xid`(`xid8`、既定値 `pg_current_xact_id()`)を足す。日ごと(UTC)のパーティション |
| パーティションを作る | logger が、起動時と 1 時間ごとに、今日から 2 日先まで作る。無い日の行が来たら(保存期間の中だけ)、その場で作る。同時に作っても壊れないよう、PostgreSQL のロックで順番にする。親の表と索引は migrate の SQL、日ごとの子の表だけは logger が作る(先の日付を SQL で書いておけないため) |
| 古いものを消す | `LOG_RETENTION_DAYS`(既定 7)を過ぎた日のパーティションを丸ごと捨てる。消した Tenant のログは 1 時間ごとに、小さく分けて消す。どちらも、リーダーの logger だけが行う(`shared/database` の `Leader`)。受け取りは全台で行う |
| 待たせない | パーティションを捨てるときは `lock_timeout` を付け、取れなければ次の回に回す(長いロック待ちで、受け取りと取得を止めないため) |
| 追尾の順番 | 複数の logger と複数のノードから届くので、時刻の順にも `id` の順にも見えるとは限らない。追尾は、トランザクションの番号 `xid` と `id` の順に読み、「今動いているどのトランザクションよりも前のもの」(`xid < pg_snapshot_xmin(pg_current_snapshot())`)だけを返す。後から前の行が現れることが無いので、抜けも重複も起きない。`database.md` の「数秒分を読み直して重複を省く」案はやめる。つなぎ直しのときに、送ったものを覚えていないため |
| 一覧の順番と cursor | 時刻の古い順(`time`、`id`)。`since` があれば、そこから新しい方へ進む。`since` が無ければ、新しい方から `limit` 件で、`next_cursor` は古い方へ進む。どちらも1ページの中は古い順。cursor は向きを持つ |
| 追尾の始まり | `Last-Event-ID` があればその次から。無ければ `since` から。どちらも無ければ、つないだ後のものから。`until` と `cursor` は `follow` と一緒に使えない(400) |
| 追尾の間 | 1 秒ごとに読む。何も無くても 15 秒ごとにコメントの行を送る(途中の機器に切られないように)。DB の接続は読む間だけ使う。書き込みの期限は送るたびに延ばす(runner の全体の書き込みの上限 30 秒で切れないように)。Workload の行が消えたら、残りを送って閉じる。runner が止まるときも閉じる |
| 同時の追尾の数 | runner の1台ごとに `MAX_LOG_FOLLOWS`(既定 200)。超えたら 429(`rate_limited`、`Retry-After`) |
| 応答の大きさ | 1ページは `limit` 件か、`message` の合計 8MiB の早い方で区切る(最低 1 件)。続きは `next_cursor` |
| 消したもの | Workload のログの API は、行が消えたら 404。その後は Tenant のログの API で取る。Tenant が無ければ 404 |
| Fluent Bit の設定 | `Merge_Log`、`K8S-Logging.Parser`、`K8S-Logging.Exclude` は使わない(利用者のログの中身や注釈で、集め方を変えられないように)。読んだ位置はノードのファイルに持つ。送れない間はノードのディスクに溜める(上限 256MB)。イメージはタグと digest で固定する |
| 権限 | Fluent Bit は `dev-docs/rbac.md` のとおり pods と namespaces を読むだけ。logger は Kubernetes を使わない |
| 検証用の環境 | logger は Docker で動かし、Docker のネットワークの固定のアドレスで Fluent Bit から届くようにする。Fluent Bit は `task k3s:up` が k3s に置く |
| logger の公開 | どの環境でも、ホストの外に公開しない |

## 作るもの

### 7a: 集めて保存する

| 層 | 中身 |
|---|---|
| migrate | `logs` の親の表、索引 `(workload_id, time, id)`、`(tenant_id, time, id)`、`(workload_id, xid, id)` |
| logger(新しいサービス。`task service:new -- logger` で足し、合わない所を直す) | model(受け取った1件の検証、切り詰め、日付)、controller(`POST /ingest`、`/healthz`)、service(保存、片付け)、repository(まとめて挿入、パーティション、片付け) |
| shared | 鍵の確認の共通化 |
| Fluent Bit | DaemonSet、設定、ServiceAccount、ClusterRole、鍵の Secret を作る手順。`task k3s:up` で置く |
| 監視 | 受け取った行数、捨てた数、切った数、書き込みの失敗の数、書き込みの遅れ(`dev-docs/concepts.md`) |
| 文書 | `architecture.md`、`database.md`、`operations.md`、`memory.md`、README |

### 7b: 取得の API

| 層 | 中身 |
|---|---|
| runner | `GET /workloads/{id}/logs`(一覧と追尾)、`GET /tenants/{id}/logs` の model、service、repository、controller |
| 文書 | `openapi.yaml`、`api.http` |

## 受け入れ条件

### 7a

- [ ] (E2E)Workload の標準出力と標準エラーが、`stream`、版、Instance の名前、時刻つきで `logs` に入る
- [ ] (E2E)16KiB を超える行が、1行に戻って入る
- [ ] (E2E)logger を止めている間に出たログが、再開した後に入る
- [ ] (E2E)実行基盤のラベルの無い Pod のログは入らない
- [ ] (E2E)鍵なし、違う鍵で logger に送ると 401
- [ ] (E2E)`kubectl auth can-i` で、Fluent Bit の権限が `rbac.md` の表のとおり
- [ ] (DB)保存期間を過ぎたパーティションだけが消え、先の日のものが作られる。2台の logger が同時に作っても壊れない
- [ ] (DB)消した Tenant のログだけが消える
- [ ] (単体)検証、切り詰め、文字の扱いが上の表のとおり
- [ ] `task check` と `task e2e` が通る

### 7b

- [ ] (E2E)`since`、`until`、`instance`、`stream`、`limit`、`cursor` で絞れる。両方の向きのページで、抜けも重複も無い
- [ ] (E2E)`follow=true` で、後から出たログが流れる。切って `Last-Event-ID` でつなぎ直すと、抜けも重複も無く続く
- [ ] (E2E)消した Workload のログが、Tenant のログの API で取れる
- [ ] (E2E)30 秒を超えて追尾がつながり続ける
- [ ] (DB)コミットの順番と `id` の順番が逆でも、追尾で抜けも重複も無い(2つのトランザクションを重ねて確かめる)
- [ ] (単体)別の Tenant と Workload のログが混ざらない
- [ ] `task check` と `task e2e` が通る

## やらないこと

- Tenant ごとの量の上限(2026-12-19 に設けないと決めた)、全文の検索、アクセスログ。
- logger と Fluent Bit をクラスタの中で動かす manifest の仕上げと、logger への NetworkPolicy(段階 10)。

## リスクと注意

- ログの多い Workload があると、DB とディスクを使い切り、実行基盤の全体に影響する(量の上限が無いため)。`dev-docs/operations.md` に、DB の大きさを見張ることを書く。
- 長く続くトランザクション(手での操作、`pg_dump` など)がある間は、追尾が遅れる(`xid` の決まりのため。抜けはしない)。
- 論理バックアップから戻すと `xid` が巻き戻り、前の `Last-Event-ID` では続きを取れない。ログの表は戻さないことを勧める(`dev-docs/operations.md`)。
- マイグレーションの番号は、並行して作る段階とぶつかる。main に入れる順に振り直す。
