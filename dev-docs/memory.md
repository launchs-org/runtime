# メモ

最終更新: 2026-12-25 01:55 JST

決まったことと、残っている課題を書く。状況が変わったら更新する。

## 決まったこと

- 2026-12-08: runner はまずシンプルにする。
- 2026-12-08: `internal/` は使わず、`openapi.yaml` は `runner/docs/` に置く。
- 2026-12-08: 最初に検証用クラスタと Kubernetes への接続認証を `main` に入れ、機能は別ブランチで作る。

- 2026-12-08: 排他と取り消しはトランザクションで行う。

- 2026-12-08: スケーリングは 0(停止)を許可する。起動時は 1 以上(2026-12-19 に変更。作成時も 0 にできる)。

- 2026-12-08: クラスタの更新はパッチではなく、manifest を作り直して置き換える。DB の内容を正とする。

- 2026-12-09: 削除は status を `deleting` にする。消え終わったことを watcher が確認して行を消す(履歴は残さない)。

- 2026-12-09: watcher は全 namespace を対象にする。クラスタ内で動かすときは、Deployment の get を ClusterRole で許可する。

- 2026-12-16: 最終的に PaaS を作る。runner はその下の実行基盤(ECS に相当)とし、用語と役割は `dev-docs/concepts.md` に従う。
- 2026-12-16: Knative は使わない。HTTP の状態を持たないアプリしか動かせず、任意のコンテナを動かす目的に合わないため。
- 2026-12-16: Spec は他のものを参照せず、中身をすべて持つ。設定の共有は PaaS が中身をコピーして行う。
- 2026-12-16: Volume は Workload から独立したリソースにする。StatefulSet は使わない。ストレージは Longhorn を想定し、ストレージクラスは環境変数で変えられるようにする。
- 2026-12-16: 外部公開は Route(Ingress)で HTTP だけ。Ingress コントローラーまで通信が届き、TLS は終端済みの前提とする。パスでの振り分けと WebSocket は最初から対応する。TCP と UDP はクラスタ内だけ。
- 2026-12-16: Tenant(= namespace)を設ける。同じ Tenant の中の通信だけを許し、他の namespace からは塞ぐ(Ingress コントローラーだけ例外)。
- 2026-12-16: 1回で終わる処理は、Workload の type を `job` にして扱う。
- 2026-12-16: 命令型をやめて reconcile にする。runner と watcher は複数台で動かしてよく、クラスタを操作する watcher は PostgreSQL のロックでリーダーを選ぶ。
- 2026-12-16: root でしか動かないイメージは、RuntimeClass で隔離したランタイムで動かす。
- 2026-12-16: 同じ host を複数の Tenant で使えないようにする。Route は Workload から独立し、向け先が止まっていれば 503 を返す。
- 2026-12-19: Route が使っている Workload の削除とポートの廃止は 409 で断る。結果は PaaS が GET で observed_spec_version と status を見て知る。ヘルスチェックは readiness と liveness の2種類。
- 2026-12-19: デプロイが失敗しても実行基盤は戻さず、報告だけする(戻すかは PaaS が決める)。待つ時間は既定 5 分で、Spec で変えられる。
- 2026-12-19: デプロイの失敗は、時間切れ、readiness が 10 秒続くまで待つこと、待っても直らない Pod の理由の3つで判断する。
- 2026-12-19: Spec は中身が違うときだけ新しい版を作る。再起動は専用の API(restart)にする(同じ Spec の送り直しで再起動する案はやめた)。
- 2026-12-19: job の Workload は1回の実行そのもの。Spec の差し替え、巻き戻し、再実行はせず、もう一度実行するなら新しく作る。停止 = 削除。既定で 3 回やり直し、上限 1 時間。終わったら結果を DB に記録して、Job と Pod はすぐ消す。
- 2026-12-19: 利用者のコンテナは root かどうかに関係なく、すべて RuntimeClass で隔離したランタイムで動かす(上の 2026-12-16 の決定を広げた)。
- 2026-12-19: Tenant の上限は作成時に PaaS が指定する。非公開レジストリの認証情報は Spec に入れる(実装は後)。
- 2026-12-19: 既定値は、止めるときの猶予 30 秒(最大 300 秒)、CPU 0.25、メモリ 256Mi。メモリは確保量と上限を同じにし、CPU に上限は設けない。
- 2026-12-19: Tenant から出ていく通信は、インターネット、DNS、自分の Tenant だけにする。クラスタ内の範囲とメタデータは塞ぐ。
- 2026-12-19: 秘密の値は DB に暗号化して保存する(鍵は環境変数)。
- 2026-12-19: Tenant の削除は中身(Workload、Volume、Route)ごと消す。
- 2026-12-19: 動いていた Workload が落ちて、作り直しても 1 分直らなければ degraded にする。Route は job には向けられない。
- 2026-12-19: 終わった job は、Volume のマウントと Workload の数の上限に数えない。
- 2026-12-19: DB を常に正とし、クラスタにあって DB に無い runner のもの(Volume も含む)は消す。
- 2026-12-19: 一時的なディスクの上限は既定 1Gi。Tenant の削除は 409 のルールを飛ばして全部消す。namespace に Pod Security の baseline を付ける。
- 2026-12-19: 同じ中身かの比較は、秘密の値を復号してから行う。鍵の入れ替えは後で作る(暗号化した値に鍵の ID は付けておく)。PostgreSQL のバックアップは運用で取る前提。
- 2026-12-19: k8s 側のものの名前は Workload の name をそのまま使う(DNS の制約、変更不可、削除中と同じ名前は 409)。
- 2026-12-19: DB のマイグレーションは AutoMigrate をやめてマイグレーションツールにする。今の deployments の行は捨てる。
- 2026-12-19: DB にクラスタの ID を記録し、組み合わせが違えば watcher は止まる。
- 2026-12-19: 新しいバージョンの初期化処理(migrate)で、k8s のリソースが最新の作り方と違えば置き換える。違いは manifest のハッシュ(注釈 launchs.org/manifest-hash)で比べる。
- 2026-12-19: ログの収集、保存、ローテーション、取得は実行基盤の仕事にする。DB なども Workload として動かし、組み合わせでシステムを作る。
- 2026-12-19: ログは標準出力と標準エラーだけを集め、PostgreSQL に日ごとのパーティションで保存する。保存期間は既定 7 日で Tenant ごとに変えられる。取得は期間指定と追尾の両方。
- 2026-12-19: 実行基盤の API に機械どうしの認証を持たせる。PaaS の鍵(全部できる)と、Spec の api_permissions の範囲だけできる Workload の鍵。権限を与えられるのは PaaS の鍵だけ。スケーラーなどを Workload として動かすため。
- 2026-12-19: ログは実行基盤と同じ PostgreSQL に入れる。
- 2026-12-19: ローリング更新は k8s の既定(25%)のまま。タグのイメージは受け取ったときに digest に固定する。リーダーが二重になっても resourceVersion と行ロックで壊れないようにする。
- 2026-12-19: 検証用の k3s は Traefik だけ有効にし、Volume は local-path(専有だけ)、RuntimeClass は空で動かす。
- 2026-12-19: watcher を、reconciler(DB → k8s)と watcher(k8s → DB)の2つのサービスに分ける。同じ DB の列を2つが書かないようにする。
- 2026-12-19: Tenant、Volume、Route にも status と reason を持たせ、削除は Workload と同じ流れにする。
- 2026-12-19: Workload の鍵は、動いている版のものだけ有効にする。
- 2026-12-19: 削除した Workload のログは保存期間まで残す。Tenant ごとのログの量の上限は今は設けない。
- 2026-12-19: long_running は count 0 でも作れる。Volume の k8s 側の名前は name のまま(Workload と同じ制約)。Ingress の名前は Route の ID から作る。
- 2026-12-19: 作り方の移行は、置き換えがすべて終わってから runner などを起動する。失敗した Workload は degraded にして次へ進む。
- 2026-12-19: API は作成と一覧だけ Tenant の下で、他は ID で指す。巻き戻しは専用の API。同時の更新は後から書いた方が勝つ。数は単位つきの整数。追尾するログは SSE。新しい API は runner/docs/openapi.yaml に書く。
- 2026-12-19: 消した Volume を使う版への巻き戻しは常に 409。PaaS が同じ name の Volume を先に作る。Tenant の name は表示用で重複してよい。
- 2026-12-19: ログの保存期間は全体で1つにする(Tenant ごとに変える決定をやめた)。ログは Fluent Bit から新しいサービス logger が受け取って DB に書く。
- 2026-12-19: DB の設計は dev-docs/database.md。削除の受け付け(delete_requested_at、runner)と状態(status、watcher)を別の列にする。Workload の鍵は reconciler が作り、watcher が使えなくする。
- 2026-12-19: ログは k8s の API(pods/log)では集めず、Fluent Bit のままにする。取りこぼしに強く、負荷が各ノードに分かれるため。
- 2026-12-19: RBAC は dev-docs/rbac.md。reconciler に ConfigMap と Secret を読む権限は与えない。namespace を Tenant に絞る仕組み(ValidatingAdmissionPolicy など)は入れず、乗っ取られたらクラスタ全体が取られるリスクを受け入れる。
- 2026-12-19: 実装の順番は dev-docs/plan.md。最初の段階で今の実装を全部消して作り直す。開発中は実行基盤を Docker で動かし、k3s の中に移すのは最後の段階。動作確認は Go の E2E テスト(task e2e)にする。
- 2026-12-19: 段階 0 を runner/foundation ブランチで作った。migrate は migrate/ の1つのサービスにし、SQL は migrate/migration に埋め込む。DB の操作は GORM のまま。検証用の環境では、kubeconfig を読めるように実行基盤のコンテナをホストの UID で動かす。
- 2026-12-19: テストの方針は dev-docs/testing.md。DB のテストは本物の PostgreSQL で、接続先が無ければ失敗にする。manifest は正解の YAML と比べる。Spec の比較は env などの並び順を無視する。列を書くサービスの決まりもテストで確かめる。

- 2026-12-21: 指定できる値の上限は小さめの既定値にし、環境変数で変えられる(concepts.md の「指定できる値の上限」)。
- 2026-12-21: Tenant から出る通信で塞ぐ範囲は環境変数 EGRESS_BLOCKED_CIDRS で必須にする。メタデータは常に塞ぐ。
- 2026-12-21: マルチアーキテクチャのイメージは、まとめた方(index)の digest に固定する。
- 2026-12-21: Workload の失敗の理由は reasons(配列)ですべて並べる。Tenant、Volume、Route は reason(1つ)のまま。
- 2026-12-21: logger は共有の鍵と NetworkPolicy で、Fluent Bit からだけ受ける。
- 2026-12-21: 実行基盤自身の監視は OTel で、メトリクス、トレース、ログ(標準出力の JSON と OTLP)を出す。Datadog には Agent の OTLP の受け口で送る。
- 2026-12-21: API の呼び出し回数は Workload の鍵だけ制限する(runner の1台ごと、メモリの中で数える)。
- 2026-12-21: 動かせる Kubernetes のバージョンの範囲をコードに持ち、migrate が確かめる。更新の手順は dev-docs/operations.md。

- 2026-12-21: 品質保証の仕組みを作った(dev-docs/review.md)。段階ごとに仕様書(dev-docs/specs/)を書いて承認を受けてから作る。実装規約は dev-docs/conventions.md。
- 2026-12-21: 自動の確認は手元(task check、hooks)と GitHub Actions の両方。golangci-lint、govulncheck、gitleaks、trivy、model と service のカバレッジ 80%。
- 2026-12-21: 1文字の名前は varnamelen では止めきれない(使う範囲が短いと見逃す)ので、tools/checks で止める。
- 2026-12-21: ハーネスは、編集のたびの整形と lint、コミットの前の task check:commit、危ない操作を断る hook。
- 2026-12-21: 段階の終わりに、観点ごとのレビュー用 agent(規約、設計、セキュリティ、テスト)と /code-review を通してから PR を作る。main へは PR を通し、利用者がマージする。
- 2026-12-21: Go を 1.27.5 に上げた(govulncheck が 1.27.4 の標準ライブラリと x/net の脆弱性を見つけたため)。govulncheck は -scan module で使う(v1.11.0 が Go 1.27 の標準ライブラリの型の確認でつまずくため)。

- 2026-12-21: テストケースは、コードが仕様どおりかと、ちゃんと動くかを確かめるもの。決めた仕様をもとに Claude が書き、仕様で決まっていない曖昧なところだけを利用者に聞く(1つずつ全部を聞く形はやめた)。仕様書のテストケースには、確かめる仕様を書く。
- 2026-12-21: API の本文は 2MiB まで、超えたら 400(invalid_request)のまま(413 にはしない)。
- 2026-12-21: 段階 0 の仕様書(dev-docs/specs/00-foundation.md)を後から書いた。作った機能でテストが無いもののうち、必須の環境変数のテストだけを足すと決めた。
- 2026-12-21: 品質の仕組み(hooks)にもテストを書き、task check で動かす。guard_bash.py は、コマンドを shell の書き方どおりに読む形に直した(正規表現だけでは、引用符の中の kubectl を断り、bash -c の中を見逃したため)。

- 2026-12-21: リポジトリをパブリックにした(非公開だと GitHub Actions の実行時間を消費するため)。main にブランチの保護をかけた(PR 必須、CI の2つの確認が必須、force push と削除は不可。管理者には強制しない)。
- 2026-12-21: このリポジトリは SHA-256 の形式なので、CI では actions/checkout を使わず、同じ形式で git init して取り出す。
- 2026-12-21: GitHub の main は古いコードを消した状態(ファイル無し)だったので、dev/quality に取り込み、中身は dev/quality のものを残した。
- 2026-12-21: 実装規約の強化を決めた(dev-docs/specs/dev-conventions.md)。DI は手で組み立て(wire.go)、モックは手書きの fake、interface は使う側に置き、グローバルな状態と init を禁止。service は手順と他を見る判定、model は1つの中で決まる規則と処理(状態の判断も model のメソッド)。意味のある値は専用の型。
- 2026-12-21: 書き方を決めた。すべての型と関数にコメント(なぜを書く)、型は役割の接尾辞、テストは Test<型>_<メソッド>、ファイル 300 行と関数 60 行などの上限、2つ以上のサービスで使うものは shared。Docker は digest 固定と build、test、実行用の3ステージ、hadolint、ヘルスチェック。
- 2026-12-21: ハーネスを足すと決めた。サービスの一覧と足し忘れの検出、service:new、Stop と SessionStart の hook、列を書くサービスの確認、k8s の patch 禁止、openapi と文書の検査。PR #1 を先にマージし、dev/conventions で作る。
- 2026-12-21: model の置き場所は、サービスごとに自分の関心を持つ(runner は検証、reconciler は manifest、watcher は状態の判断)。shared/model には値の型と全員が同じ意味で使うものだけ。DB の行の構造体もサービスごとに、自分の列だけを持つ。DB のテストは build タグ dbtest、healthcheck は DB 接続とクラスタの ID、コメントは生成コードと _test.go 以外の全部。
- 2026-12-21: 実装規約の強化を dev/conventions に実装した。main.go は起動と停止だけで、組み立ては wire.go、ヘルスチェックは healthcheck サブコマンド。reconciler と watcher の同じコードは shared/service(Loop)と shared/database(ClusterRepository)に移した。Dockerfile は digest 固定の3ステージ。tools/checks にコメント、行数、層の公開関数、テストの名前、dbtest タグ、サービスの足し忘れ、Dockerfile の形、列を書くサービス、文書の参照を足した。hadolint と redocly は digest 固定の Docker イメージで動かす。
- 2026-12-21: API を変えたときの文書の確認は、tools/checks ではなく Claude の hook で知らせるだけにした(止めない)。Stop の hook は `task check` が作る .tools/last-check-ok の印で、Go を変えた後に check を通したかを見る。仕様書との違いは dev-docs/specs/dev-conventions.md の末尾にある。
- 2026-12-21: 段階 0 の残りを仕様書(00a、00b)にして PR #4 で承認を受けた。Kubernetes のバージョンの確認は migrate の最初の手順(範囲の外なら DB にもクラスタの記録にも触れない)。監視は PR を分け、メトリクスは土台の分だけ。
- 2026-12-21: 段階 0 の監視(OTel)を実装した。送り先が無ければ標準出力の JSON だけ。区間とメトリクスのラベルに ID の入ったパスと秘密の値を入れない。sloglint は `context: scope`(context が使える場所だけ InfoContext にする)。メトリクスは土台の分だけ(runner の API、リーダーの gauge、DB の接続)。
- 2026-12-21: 段階 0(土台)が完了した(PR #1、#2、#3、#5、#6)。次は段階 1(Tenant)。Tenant の既定の上限は小さめ(CPU 2000、メモリ 4096MiB、一時的なディスク 10240MiB、Volume 50GiB、Workload 10個)で環境変数で変えられる。INGRESS_NAMESPACE は EGRESS_BLOCKED_CIDRS と同じく必須。
- 2026-12-22: 段階 1(Tenant)の仕様書(dev-docs/specs/01-tenant.md)を PR #7 で承認。既定の上限は小さめで、INGRESS_NAMESPACE は必須。
- 2026-12-22: 段階 1 を runner/tenant で実装した。Kubernetes の manifest は、層の規則(model は k8s.io を使えない)に合わせて、reconciler の model ではなく cluster で組み立てる。Tenant の namespace の中の NetworkPolicy と ResourceQuota の名前は固定(launchs-tenant)。reconciler は namespace にラベル(managed-by、tenant-id、Pod Security の baseline)を付け、実行基盤の印の無い namespace は消さない。watcher は3つがそろって初めて ready にする。行を読むだけの構造体は TableName を持たせず、Table で指す(列を書く確認に引っかからないため)。
- 2026-12-22: 段階 2a(Workload の runner と DB)を runner/workload で実装した。API は DB に書くだけで、反映は 2b。暗号化は shared/secret(AES-GCM、鍵は環境変数 SECRET_ENCRYPTION_KEY、鍵の ID は鍵の SHA-256 の先頭 8 バイト)。秘密の値は型(Value)で包み、文字列、JSON、ログに値が出ない。イメージは go-containerregistry で digest に固定し、トランザクションの外で問い合わせる(401、403、404 は image_not_found、429、5xx、時間切れは registry_unavailable)。まだ使えない項目は受け取った上で 400 にする。model は受け取った入力(SpecInput)を検証してから Spec にし、版と digest は Publish で決める。Workload の数は削除中も数え、Tenant を FOR UPDATE でロックして数える。
- 2026-12-22: 段階 2a のレビューの指摘を直した。秘密の値の型は中身をポインターで持ち(非公開のフィールドに入れても fmt が値を出さない)、暗号文は置き場所(Workload の ID、版、種類、名前)に結び付ける。value と content は必須。generation と observed_generation で、変えた直後の古い running を返さない。レジストリは接続の直前に実際の IP を確かめ(SSRF)、REGISTRY_ALLOWED_CIDRS で許す範囲を足せる。レジストリの応答の本文はエラーの文に入れない。Spec の一覧の limit は 1 から 20(既定 10)。
- 2026-12-22(決めたこと): 公開のアドレスかの判断は netip の IsGlobalUnicast だけに頼らず、範囲の一覧(CGNAT、198.18/15、240/4、NAT64、6to4 など)も見る。6to4(2002::/16)は、公開のアドレスを指していても全体を断る(今は使われず、内部を指す抜け道になるため)。
- 2026-12-22: 段階 2b(reconciler、watcher、E2E)を reconciler/workload で実装した。Workload の反映は、Deployment を replicas 0 で作ってから、持ち主つきで ConfigMap と Secret、Service、ハッシュ付きの置き換えの順(途中で落ちたらハッシュが無いので続きから)。Deployment を作る直前に DB の行を読み直す。Service は selector とポートだけを比べる。持ち主(workload-id)の違うものは、reconciler は触らず、watcher は無いものとして扱う(削除が終わらなくならないため)。watcher の stopped は、count 0 で Pod が無く、Deployment があれば replicas も 0 のとき。E2E は nginx:1.27-alpine だけを使い、通信の制限は同じ Pod から届くはずの先にも届くことを確かめる。

- 2026-12-22: 段階 2b のレビューの指摘を直した。ConfigMap と Secret の名前に持ち主の UID の先頭 8 文字を入れ、置き換えの前に読み直して UID と世代を確かめる。差の検出は注釈のハッシュ(台数を除く)と DeepDerivative と、0 値の別の比較。復号は作る直前だけ。台数がそろうまで ConfigMap と Secret を毎回作ろうとする。所有の判定は `WorkloadID.OwnedBy` の1つ。Tenant の反映が失敗した回は、その Tenant の Workload を反映しない(削除は行う。`TenantResults`)。watcher は終わった Pod を数えず、持ち主の違うものは失敗にし、新しい世代の判断を古い判断で上書きしない。ResourceQuota に pods、NET_RAW を外す、QPS 100。runner は files の path 合計 1024 バイト、memory_mib 16 以上(`MAX_MEMORY_MIB` が 16 未満なら起動しない)。k3s は `task k3s:ip6tables` でノードの IPv6 を塞ぐ。informer への移行は段階 9。
- 2026-12-22(決めたこと): ハッシュは台数を除いた中身で作り、台数は replicas そのもので比べる(台数だけを変える回と、新しい中身を作る回を区別し、0 台や台数を減らす回が復号に頼らないため)。
- 2026-12-22: 段階 7a(ログの収集と保存)を logger/ingest で実装した。Fluent Bit 4.0.14(タグと digest で固定)が `/var/log/containers` を CRI で読み、組み込みのフィルタ(nest、modify、grep、record_modifier)で実行基盤のラベルの無い Pod を捨てて logger の形にし(Lua のフィルタは、起動直後の数千件で stack overflow になり、全件が失敗して素通りしたので使わない。原因は未確認)、HTTP で送る。HTTP 出力は 5xx と 408 と 429 と通信の失敗を送り直し、それ以外の 4xx(401、413 を含む)は捨てる(ソースで確認)ので、logger の 400 と 401 は送り直されない。再送の間隔は最大 10 秒、送れない間はノードのディスクに 256MB まで溜める。
- 2026-12-22: logger は Kubernetes を使わず、受け取りは全台、片付け(パーティションの作成と削除、消した Tenant のログの削除)はリーダーだけ。パーティションの名前と範囲は `model.Day` が日付から作る(外の文字列は SQL に入れない)。鍵の確認は `shared/model.SharedKey`、Bearer の読み方は `shared/httpauth`、DB のヘルスとヘルスチェックの呼び出しは shared に移した(runner と共有)。検証用の環境の鍵は `task k3s:up` が毎回作り(`.k3s/logger-ingest-key`)、logger には環境変数、Fluent Bit には Secret で渡す。

- 2026-12-22: 段階 3a のレビューの指摘を直した。ポートの名前は通信の種類と番号(`t80`、`u53`)にし、入れ替えが終わるまで Service に今のポートを残す(合計 100 個まで、`targetPort` は今のまま)。ConfigMap と Secret の名前に Spec の行の指紋を足す。`minReadySeconds: 10`。置き換える直前に `generation` を確かめる。watcher の `stopped` に Pod のひな形の版の条件を足す。`restart_generation` を書く列に足した。今の版の行が無いのは 500。Spec の一覧は 8MiB で切る。秘密でない項目が違えば復号しない。
- 2026-12-22: 段階 3a(デプロイと巻き戻し)を runner/deploy で実装した。比較は model の純粋なメソッド(`Spec.SameContent`)で、復号は service が渡す関数。デプロイの保存は、Tenant を FOR SHARE、Workload を FOR UPDATE でロックした後に、別の文で今の版と一番大きい版を読む。同じ中身のデプロイ、今の版への巻き戻し、同じ台数への変更は何も書かない。コンテナのポートに name から作る短い名前を付け、Service の targetPort をその名前にし、ポートの無い版では Service を消す。
- 2026-12-22(決めたこと): 巻き戻しの版が int32 を超えるときは 404(DB を呼ばない)。`version` が 1 未満は 400。削除中の Workload には、同じ中身のデプロイでも 409(何も変わらないと言わない)。
- 2026-12-22(決めたこと): 3a の /code-review の指摘を直した。0 台から増やすときは、増やす前に ConfigMap と Secret を作り、作れなければ増やさない。古い版のポートは今の Service から読まず、Deployment の注釈 `launchs.org/serving-ports` に、最後に入れ替えが終わった版のものを持つ(終わっていない版のポートは次のデプロイで届かなくなる)。ConfigMap と Secret の名前の指紋は、版、作った時刻、env、files だけから作り、符号化に失敗したらエラーにする。
- 2026-12-22(決めたこと): 終わった版のポートの注釈は、置き換えの時だけでなく、入れ替えが終わったのを見た回に注釈だけ更新して記録する(Pod が一時的に足りない間に次の版が来ても、動いている版のポートを忘れないため)。空の値の注釈は「ポートの無い版が終わった」を表す。
- 2026-12-22: レビューの進め方を変えた。コードの PR ごとに敵対的レビューと /code-review、4 観点は段階の最後に 1 回。確認とレビューは並べて進める。行ったテストとレビューは、段階ごとの報告書(dev-docs/reports/)にまとめて PR に含める。
- 2026-12-22: 使う量を抑えるため、レビューの進め方をもう一度変えた(上の形はやめた)。コードの PR は /code-review を 1 回(low。認証、秘密の値、削除は medium)、敵対的レビューは危ない所だけ、4 観点は頼まれたときだけ、agent は並べない。レビューと CI が通った PR は Claude がマージしてよい(dev-docs/review.md の「レビューの通し方」)。
- 2026-12-22: 段階 7a のレビューの指摘を直した。長い行は Fluent Bit でつながず、CRI を1行ずつ読んで続きの印(`logs.partial`)を付け、つなぐのは使う側にする(つなぐと、改行なしで出し続けるコンテナ 1 つで Fluent Bit が落ちたため)。書き込みは `unnest` の1つの INSERT。応答は、受信の途切れと時間切れと同時 8 本の超過が 503、JSON の書き方の誤りだけ 400(Fluent Bit は 4xx を捨てるため)。消した Tenant のログは索引の飛ばし読みで Tenant を集め、Tenant ごとに小さく分けて消し終わるまで続ける。古いパーティションを捨てる前に DB の時計と比べる(5 分)。DB の接続の上限は logger 12、runner 40、reconciler と watcher 10。runner の呼び出しの計測は `shared/httpobserve` に移した。断ったことは 1 分に 1 回の警告にする。Fluent Bit は Tenant の namespace のファイルだけを読み、ラベルを取れなかったものは捨てずに logger が数える。
- 2026-12-22: 検証用の k3s は、`K3S_SLOT`(0 か 1)で 2 つ同時に立てられる。スロット 1 の runner は 18082、logger は 18083(スロット 0 の logger の 18081 とぶつからないため)。

- 2026-12-22: 段階 3b を watcher/judge で実装した。状態の判断は watcher の model の純粋な関数(時計は引数)。反映の途中か後かは `settled_generation` と `generation` だけで決め、`unready_since` は一度入れたら動かさず、変わらない判断は書かない。時間切れは `progressDeadlineSeconds` ではなく watcher が測る(下限 30 秒)。理由は決まった日本語だけで、Kubernetes の文は DB にも応答にも出さない。readiness を省いたときは、番号が一番小さい http か tcp のポートへの TCP 接続。Event は読まない(段階 5 で要るかを決める)。

- 2026-12-22: 初めて加わる人向けの開発ガイドを dev-docs/guide に作った。関数の一覧は手で書かず、コードのコメントから `task docs:code` で作る(手で書くと古くなるため)。細かい決まりは今までの文書を正とし、ガイドは入口にする。
- 2026-12-22: 段階 7b のうち一覧の API を runner/logs で実装した。追尾(`follow=true`)は次の PR で、それまでは 400。応答の行には `partial` を入れる。
- 2026-12-22: 段階 7b の追尾を runner/logs-follow で実装した。同時の追尾は runner の1台ごとに `MAX_LOG_FOLLOWS`(既定 200)。読み込みは専用の接続 10 本(本体は 30 本にした)。
- 2026-12-22: 段階 4(job)の仕様書(dev-docs/specs/04-job.md)を承認。結果を記録して 30 秒後に Pod を消す、時間の上限はやり直し全部の合計、job の ports と health_check は 400、実行を始めた後に Job が無くなっていたら作り直さず failed(列 job_started_at)。
- 2026-12-22: 段階 4a(job の API と DB)を runner/job で実装した。実行と結果の記録は 4b。
- 2026-12-22: 段階 4b を reconciler/job で実装した。`InvalidImageName` は runner がイメージを digest に固定するので API からは起こせず、単体テストだけで確かめる(E2E の受け入れ条件から外した)。
- 2026-12-23: 段階 5(Volume)の仕様書を承認。共有の Volume は受け付ける(本番は Longhorn の予定)。
- 2026-12-23: 段階 5a(Volume の API と DB)を runner/volume で実装した。watcher が実際の容量を `observed_size_gib` に書き、要求より小さい間は API で `resizing`(増やした直後に `ready` と返さないため)。
- 2026-12-23: 段階 5b(PVC の反映と状態)を reconciler/volume で実装した。容量を増やすのを断られた理由は PVC の注釈に置く(reconciler は DB の状態の列を書かないため)。
- 2026-12-23: 段階 5c(Spec の mounts)を runner/mounts で実装した。これで段階 5 は終わり。専有の決まりは Volume の行をロックして確かめる。
- 2026-12-23: 段階 5c の不具合を直した。今の版への反映が終わるまで(`settled_generation` が `generation` と違う間)は、最後に反映が終わった後で外れた版(列 `superseded_versions`)の mounts も使用中とみなす。反映が終わらないまま版を切り替えると、途中の版の Instance が書いているディスクを、別の Workload も使えてしまったため。
- 2026-12-23: 利用者が、段階 6 から 10 の仕様書の承認を Claude に任せた。仕様書は Claude が書き、見直してから承認にして、続けて実装する。
- 2026-12-23: 段階 6(Route)の仕様書を、見直して直した上で承認。Ingress コントローラーは Traefik。path は使える文字を並べて許す(ルールへの注入を防ぐ)。前方一致は `/` の区切りごと。付け替えの反映は `generation` で分かるようにする。
- 2026-12-23: 段階 6a(Route の API と DB)を runner/route で実装した。host の取り合いは、助言ロックと排他制約の両方で防ぐ。
- 2026-12-23: 段階 8(Workload の鍵)の仕様書を、見直した上で承認。鍵の値は乱数ではなく、鍵の ID から暗号化の鍵で導く。Workload の鍵で使える API は対応表に登録したものだけで、対象が無いときも 403。
- 2026-12-23: 段階 8a(権限、鍵の確認、回数の制限)を runner/workload-key で実装した。
- 2026-12-23: 段階 8b(鍵を作る、渡す、使えなくする)を reconciler/workload-key で実装した。reconciler に必須の環境変数 `LAUNCHS_API_URL` と `LAUNCHS_API_CIDRS` が増えた。検証用の runner は固定のアドレス(スロット 0 は 172.28.0.60)。
- 2026-12-23: 段階 6b(Ingress の反映と状態)を reconciler/route で実装した。これで段階 6 は終わり。検証用の k3s で Traefik を有効にし、外からの通信を E2E で確かめる。
- 2026-12-23: logger は、同時の上限(8)を超えた呼び出しを、すぐに断らず 5 秒まで待たせる。CI の `TestLogs_SurvivesLoggerDowntime` の失敗は、ログの欠けではなく、一斉の送り直しの 7 割を断っていて、90 秒の間に入り切らなかったため(CI の記録で確認)。
- 2026-12-23: 段階 9(DB に無いものと古い版の片付け、作り方の移行、watch)の仕様書を、見直した上で承認。残す版は新しい方から 10 個(`SPEC_HISTORY_LIMIT`)。作り方の移行は、migrate ではなく reconciler のイメージのサブコマンドで行う(manifest の組み立てが reconciler にあり、サービスどうしの import を禁止しているため)。
- 2026-12-23: 段階 9a(片付け)を reconciler/orphans で実装した。`specs` と `workload_api_keys` の行を消すのは reconciler(Kubernetes のものを先に消す必要があるため)。
- 2026-12-23: 段階 9b(作り方の移行)を reconciler/manifest-migration で実装した。reconciler のリーダーのロックを取って動き、古い reconciler が残っていれば失敗する(互いに置き換え続けるのを防ぐため)。
- 2026-12-23: 段階 9c(watch)を dev/kube-cache で実装した。手元の写しは「何もしなくてよい」の判断だけに使い、書くときは必ず API を読み直す。写しができなくても仕事は止めない。
- 2026-12-23: 段階 10(クラスタの中で動かす)の仕様書を、見直した上で承認し、dev/in-cluster で実装した。manifest は `deploy/`(kustomize)。PostgreSQL はクラスタの外に置く。Workload から API への通信は、クラスタの中では namespace で許す(`LAUNCHS_API_NAMESPACE`)。`launchs-system` から出る通信は絞らない。
- 2026-12-23: 検証用の Talos(kubeconfig の `admin@home-cluster`)でも launchs を動かしてよいことにした。hook は、`--context` で名指ししたときだけ通す(指定が無ければ今までどおり断る)。
- 2026-12-23: 動かせる Kubernetes の範囲を 1.32 から 1.36 に広げ、検証用の k3s を 1.36.3 に上げた(検証用の Talos と同じ版)。
- 2026-12-23: 検証用の Talos にあった前の版の launchs(v2)は、利用者の指示で消した。新しい launchs は `task talos:up` で入れる(`deploy/talos`)。元からある Traefik は Ingress を読まない設定なので、Route 用の Traefik を別に立てる。
- 2026-12-23: クラスタの DNS のドメインを決め打ちしない(環境変数 `CLUSTER_DOMAIN`、既定は `cluster.local`)。検証用の Talos は `test-cluster.local` で、`internal_address` が引けない名前になったため。manifest の中のアドレスは、ドメインを書かずに `.svc` で止める。
- 2026-12-23: Pod に中身を差し込むもの(Datadog など)があるクラスタでは、Tenant の Pod から外す。`baseline` に断られて1つも動かないため。検証用の Talos では MutatingAdmissionPolicy で目印を付ける(`deploy/talos/infra/no-injection.yaml`)。
- 2026-12-23: 状態の履歴(`workload_events`)と、終わった Instance の記録(`instance_exits`)を足した(段階 11、watcher/events)。今の状態しか持たず、いつ落ちていつ直ったかが分からなかったため。利用者の承認済み。既定で 30 日、Workload ごとに 1000 件まで。終わった Instance は、読み直しでは取りこぼすので、watch の通知から集める。
- 2026-12-23: watcher は、変わったものをキューに積んで 1 つずつ見直す(利用者の提案)。キューには実行基盤の種類と ID だけを積み、出来事は積まない。Kubernetes の変化を直す所だけを替えれば、別の基盤でも使えるようにするため。終わった Instance の記録は、リーダーでない台も行う。
- 2026-12-23: drain を安全に行う仕組み(PodDisruptionBudget、ノードに分けて置く設定)は入れない。実行基盤の役目は、落とされた後に自分で戻ることまで(利用者の判断)。
- 2026-12-23: `task check` は、モジュールごとの lint とテストを並べて動かす。hooks のテストだけは後にする(`shared` の中に一時的な Go のファイルを作り、本体のテストがそれを拾って落ちるため)。
- 2026-12-23: Claude が毎回読む文書を `CLAUDE.md` と `rules.md` だけにした(約 19 万文字を読んでいて、操作のたびに読み直されるため)。PR の確認は変えた所だけ、main は全部(利用者の承認済み)。

- 2026-12-27: パイプラインの定義は PaaS が持ち、実行基盤は渡された 1 回分を実行するだけにした(利用者)。step は job の Workload にして、ログや結果の API をそのまま使う。
- 2026-12-27: workspace は専有の Volume(順番に 1 つずつ動くので、共有は要らない)。次の step は、前の Pod が消えるのを待たずに始める(待つと step ごとに 30 秒延びるため)。

## まだ無いもの

- イメージをレジストリに送る仕組みと、自動のデプロイ。
- 本番の上書き(`deploy/base` に重ねるもの)。クラスタが決まってから書く。
- architecture.drawio は段階 0 より前の形のまま。
- CNI の問題(利用者の判断待ち): k3s 標準の NetworkPolicy(kube-router)は、Pod の起動から約 1 秒の間は制限が効かず、IPv6 のリンクローカルで別の Tenant に届く。コードでは直せない(`dev-docs/concepts.md` の「前提」、`dev-docs/operations.md`)。検証用の k3s は IPv6 だけノードで塞ぐ。起動直後の約 1 秒の穴は塞いでいない。
- 2026-12-25: リポジトリの名前を v3 から runtime に変え、実行基盤だけのものにした。PaaS は paas-v3 で作り、runner の API だけを使う。直すたびに互いの CI を待たずに済み、基盤を PaaS 以外からも使えるため。

## 考慮事項

- 2026-12-19 に古い実装(命令型の runner、`deployments` テーブル、AutoMigrate)をすべて消した。それに関わる注意(コミット前の失敗で DB と k8s がずれるなど)は、reconcile の形では起きないので消した。
- DB の接続には `idle_in_transaction_session_timeout`(30 秒)と TCP の keepalive(約 25 秒で切断とみなす)を付けている(shared/database)。リーダーの接続が切れたことに PostgreSQL が気づくまでの間は、古いリーダーと新しいリーダーが同時に動くことがある。
