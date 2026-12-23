# テストの一覧

`task test:list` が、テストの関数のコメントから作る。手で直さない。

Go のテストの関数は 753 本。うち E2E(検証用の k3s)が 67 本、本物の PostgreSQL を使うものが 131 本。1本の中で、表の形で多くのケースを確かめるものが多い。
品質の仕組み(hooks、lint の設定、サービスを足す道具)のテストは Python で、ここには入らない(`dev-docs/testing.md`)。

## e2e(67 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIKey_FromInside` | 権限のある Workload の中から対象の台数を変えられることと、権限の無い Workload からは API に届かないことを確かめる。 |  |
| `TestAPIKey_Permissions` | 権限に無い操作、他の Workload、他の Tenant が 403 になることと、回数の制限を確かめる。 |  |
| `TestAPIKey_Rotation` | 入れ替わった古い版の鍵と、削除した Workload の鍵が使えなくなり、巻き戻すと新しい鍵になることを確かめる。 |  |
| `TestCleanup_Orphans` | DB に行の無い、印の付いたものが消え、印の無いものと、行のあるものは残ることを確かめる。 |  |
| `TestCleanup_OldVersions` | 残す数(検証用は 5)を超えた古い版の、行と ConfigMap が消え、今の版と巻き戻しが使えることを確かめる。 |  |
| `TestDeploy_FailingVersionKeepsOldPort` | 起動に失敗する版をデプロイしても、ポートの name、番号、protocol、有無のどれを変えても、 古い版の Pod が動き続け、同じ Tenant から古い番号で届き続けることを確かめる。 失敗のさせ方は2つ。存在しないコマンド(コンテナが一瞬も動かない)と、起動してすぐ落ちる版(readiness を通る前に落ちる。 minReadySeconds で、準備できたとみなされない)。最後に、動く版を送ると、新しい番号だけになる。 |  |
| `TestDeploy_PortChanges` | デプロイでポートが変わる間の通信を確かめる。 - 番号を変えるデプロイの途中(新しい版が起動に失敗して、古い版が動き続ける間)は、Service に古い番号も残り、 同じ Tenant から古い番号で、古い版の Pod に届き続ける。入れ替えが終わったら、新しい番号だけになる - ポートを無くすと、入れ替えが終わってから Service が消え、足すと作られる - 同じ番号の TCP と UDP のポートを持てる |  |
| `TestDeploy_VersionsAndRollback` | デプロイと巻き戻しの流れを確かめる。 - 中身を変えると版が増え、反映が追いついてから running になり、新しい中身が届く - 同じ中身(秘密の値を含む)を送り直しても、版が増えず、DB も Pod も変わらない - 巻き戻すと前の版の中身で動き、版は増えない。その後のデプロイは、一番大きい版 + 1 |  |
| `TestDeploy_Rejections` | デプロイと巻き戻しの断り方を確かめる。 入力の誤りの場所に spec. が付かないこと、イメージが無いときの場所が image であること、削除中は 409 になること。 |  |
| `TestDowntime_CatchesUp` | reconciler と watcher を止めている間に変わったものに、再開した後で追いつくことを確かめる。 実行基盤を止めるので、並べて動かさない。 |  |
| `TestDowntime_ManifestMigration` | 作り方の変わった(注釈のハッシュが違う)Workload だけが、移行で置き換わることを確かめる。 実行基盤を止めるので、並べて動かさない。 |  |
| `TestRunner_HealthzWithoutKey` | (コメント無し。名前のとおり) |  |
| `TestRunner_APIRejectsMissingOrWrongKey` | (コメント無し。名前のとおり) |  |
| `TestRunner_UnknownPathIsNotFound` | (コメント無し。名前のとおり) |  |
| `TestMigrate_RecordedCluster` | migrate が、DB に検証用のクラスタの ID を記録している。 |  |
| `TestHealth_CrashLoopKeepsOldVersion` | すぐ落ちる中身で crash_loop が付き、時間切れで degraded になり、 古い版の Pod が動き続けることと、正しい中身を送ると running に戻ることを確かめる。 |  |
| `TestHealth_OutOfMemory` | メモリを使い切る中身が、時間切れを待たずに degraded(oom_killed)になることを確かめる。 |  |
| `TestHealth_ImagePullFailure` | 取れないイメージに image_pull_failed が付き、時間切れで degraded になることを確かめる。 |  |
| `TestHealth_QuotaExceeded` | Tenant の上限を超える台数にすると degraded(quota_exceeded)になり、戻すと running に戻ることを確かめる。 |  |
| `TestHealth_Restart` | 再起動で、Pod がすべて入れ替わり、版は増えず、入れ替わる前に running にならないことを確かめる。 |  |
| `TestHealth_Readiness` | readiness が通らない版が running にならず、理由が付き、時間切れで degraded になることを確かめる。 |  |
| `TestHealth_Liveness` | liveness が失敗すると、コンテナが再起動されることを確かめる。 |  |
| `TestHistory_InstanceGone` | Instance が1つ消えて直るまでが履歴に残り、消えた Instance の終わり方とログを後から読めることを確かめる。 |  |
| `TestHistory_Crash` | 同じ Instance の中で落ちて再起動するたびに、終了コードが残ることを確かめる。 |  |
| `TestHistory_Job` | 終わった job の履歴と終了が、Pod を消した後も残ることを確かめる。 |  |
| `TestDowntime_WatcherKilled` | リーダーの watcher が仕事の途中で落ちても、もう1台が続け、その間に消えた Instance も残ることを確かめる。 実行基盤を止めるので、並べて動かさない。 |  |
| `TestJob_Succeeds` | env と秘密の値が届き、成功が記録され、後で Job と Pod が消えてもログが取れて、 終わった job が数の上限に数えられないことを確かめる。 |  |
| `TestJob_Fails` | 0 以外で終わる job が retries 回やり直してから failed になることを確かめる。 |  |
| `TestJob_TimeoutAndDelete` | 時間の上限を超えた job が failed になることと、実行中の job を消せることを確かめる。 |  |
| `TestLogsAPI_ListAndAfterDelete` | ログの一覧を両方の向きと絞り込みで読めて、 消した Workload のログが Tenant のログの API で取れることを確かめる。 |  |
| `TestLogsAPI_Follow` | 追尾で後から出たログが流れ、つなぎ直しで抜けも重複も無く続き、 30 秒を超えてつながり、Workload が消えると閉じることを確かめる。 |  |
| `TestLogs_NoNewlineFloodDoesNotStopOthers` | 改行なしで大量に出し続けるコンテナがあっても、Fluent Bit が再起動せず、 同じノードの別の Tenant の、番号つきの行が欠けずに入ることを確かめる(行をつなぐ作りだと、メモリが尽きて落ちた)。 |  |
| `TestLogs_LargeArgsWorkloadLogs` | args が 40KiB の Workload(Pod の情報が既定の 32KB を超える)のログが入ることを確かめる。 Pod の情報を読めないと、ログが記録も残さず捨てられていた。 |  |
| `TestLogs_FluentBitClusterRole` | Fluent Bit の ClusterRole の rules が、dev-docs/rbac.md の表と完全に同じことを確かめる (許可の判定だけでは、余計な権限が足されても気づけない)。 |  |
| `TestLogs_LoggerMetricsReachCollector` | logger のメトリクスと、リーダーかどうかの gauge が、Collector に届くことを確かめる。 |  |
| `TestLogs_CollectsStreamsAndLongLines` | Workload の標準出力と標準エラーが、stream、版、Instance、時刻つきで logs に入り、 16KiB を超える行が1行に戻り、上限を超える行が切られることを確かめる。 |  |
| `TestLogs_SurvivesLoggerDowntime` | logger を止めている間に出たログが、再開した後に、1行も欠けずに入ることを確かめる。 logger を止めるので、並べて動かさない(ほかのログのテストは、並列の組なので、これが終わってから動く)。 |  |
| `TestLogs_IgnoresPodsWithoutPlatformLabels` | 実在する Tenant と Workload の ID のラベルを持っていても、 実行基盤の印(managed-by=runner)が無い Pod、ID の形が違う Pod のログは入らず、同じ Tenant の実行基盤の Workload のログは入ることを確かめる。 |  |
| `TestLogs_IngestAuth` | 鍵なし、違う鍵で logger に送ると 401、正しい鍵なら 200、読めない本文は 400 になることを確かめる。 |  |
| `TestLogs_DeletedTenantLogsAreRemoved` | Tenant を消すと、その Tenant のログが消え、残っている Tenant のログは残ることを確かめる。 片付けの間隔は、検証用の環境では 5 秒(deploy/k3s/config)。 |  |
| `TestNetwork_ControlWithoutPolicy` | 制限の無い namespace の Pod を対照にして、Tenant の制限が効いていることを確かめる。 同じスクリプトで、制限の無い Pod からは、kube-dns のメトリクスと API サーバーに届く(だから、Tenant の中から届かないのは、 制限のためだと分かる)。インターネットにも届く。一方で、制限の無い Pod からも、Tenant の Workload には届かない (受ける側の制限。Ingress コントローラーの namespace 以外からの通信は受けない)。 |  |
| `TestNetwork_IPv6LinkLocal` | 別の Tenant の Pod に、IPv6 のリンクローカルのアドレスで届かないことを確かめる。 k3s 付属の NetworkPolicy は IPv4 だけを制限するので、何もしなければ、同じノードの Pod どうしは、IPv6 で届いてしまう (dev-docs/operations.md の「クラスタに求めること」)。検証用のクラスタでは、task k3s:ip6tables が、ノードで IPv6 を落とす。 |  |
| `TestNetwork_TenantIsolation` | 通信の制限(段階 1 から持ち越し)を確かめる。 同じ Tenant の中には name だけで届き、クラスタの DNS で名前を引ける。 他の Tenant、kube-system、Kubernetes の API サーバーには届かず、インターネットには届く。  メタデータ(169.254.169.254)は、検証用のクラスタ(Docker の中の k3s)には、そもそも応答する相手が無いので、 「塞いでいるから届かない」と「相手がいないから届かない」を区別できない。ここの metadata の確認は、塞ぐ規則が 入ったことの確認にはならず、塞ぎ方(EGRESS_BLOCKED_CIDRS に常に入れる)は manifest のテストで確かめている。 本物のメタデータがあるクラウドでの確認は、運用で行う(dev-docs/operations.md)。 |  |
| `TestObservability_RunnerTraceReachesCollector` | runner の API を呼ぶと、Collector にトレースとメトリクスが届き、runner のログに同じトレースの ID が入る。 |  |
| `TestObservability_LeaderGaugeReachesCollector` | reconciler と watcher が、リーダーかどうかの gauge を Collector に送っている。 |  |
| `TestPlatform_Network` | 実行基盤のサービスに、許したものからだけ届くことを確かめる。 ほかのテストがサービスを止める(Pod の IP が変わる)間に動かないよう、並べて動かさない。 |  |
| `TestRBAC_ExactlyTheTable` | 各 ServiceAccount にできることが、dev-docs/rbac.md の表とちょうど同じ(多くも少なくもない)ことを確かめる。 |  |
| `TestRoute_Traffic` | host と path で振り分け、付け替え、停止で 503、削除で届かなくなることを、外からの通信で確かめる。 |  |
| `TestRoute_Conflicts` | 断るべき作成、向け先の削除、ポートを無くすデプロイと巻き戻しと、Tenant の削除で全部消えることを確かめる。 |  |
| `TestRoute_WebSocket` | Route を通して WebSocket の握手ができ、その後に両方向に流れることを確かめる。 |  |
| `TestTenant_RejectsBadBodies` | JSON でない本文と、知らない項目と、必須の項目の抜けを断ることを確かめる。 |  |
| `TestTenant_CreateBecomesReady` | 作った Tenant が ready になり、namespace と上限と通信の制限ができることを確かめる。 |  |
| `TestTenant_UpdateQuota` | 上限を変えると ResourceQuota も変わることを確かめる。 |  |
| `TestTenant_ListAndGet` | 一覧と取得が同じ内容で、limit と cursor で区切れることを確かめる。 |  |
| `TestTenant_Delete` | 削除すると deleting になり、namespace が消えた後で 404 になることと、削除中の変更が 409 になることを確かめる。 |  |
| `TestTenant_RestoresNamespaceLabels` | Tenant の namespace から Pod Security のラベルを手で外されても、 reconciler が戻すことを確かめる。外されたままだと、特権コンテナや hostPath を Kubernetes が拒否しなくなる。 |  |
| `TestVolume_MountKeepsData` | 書いたデータが再起動と差し替えの後も残ること、専有の決まり、増やせない理由を確かめる。 |  |
| `TestVolume_JobThenDelete` | job がマウントして書いた Volume を、終わった後は削除でき、 消した Volume を使う版には、作り直すまで戻せないことを確かめる。 |  |
| `TestVolume_Lifecycle` | 作ると ready になり、減らせず、上限を超えられず、削除すると PVC と行が消えることを確かめる。 |  |
| `TestWorkload_EnvAndFiles` | env と files が、秘密の値も含めてコンテナに届き、$(NAME) を含む args がそのまま届くことと、 秘密の値が API の応答と DB に平文で無く、Kubernetes では Secret にだけ入っていることを確かめる。 |  |
| `TestWorkload_ScaleUpFromZeroContent` | env と files を持つ Workload を 0 台で作り、台数を増やすと、 設定の無い Pod が起動に失敗せず(増やす前に ConfigMap と Secret を作る)、中身が、秘密の値も含めて届くことを確かめる。 |  |
| `TestWorkload_SelfHeal` | Deployment を手で消されても(Background で消す。Pod は後から消える)、 reconciler が同じ中身で作り直し、running に戻ることを確かめる。 作り直した Deployment は UID が違うので、ConfigMap と Secret の名前も新しくなり、古いものとぶつからない。 |  |
| `TestWorkload_Eviction` | 一時的なディスクの上限を超えた Pod が追い出され(Failed の Pod が残る)ても、 count を 0 にすれば、残った Failed の Pod を数えずに stopped になることを確かめる。 |  |
| `TestWorkload_RejectsInvalid` | 上限を超える値、無いイメージ、不正な name、大きすぎる Spec は 400、数の上限は 409 になることを確かめる。 |  |
| `TestWorkload_Lifecycle` | nginx を 2 台で動かし、状態、digest、Service、Instance、名前の重複、削除までの流れを確かめる。 |  |
| `TestWorkload_NameInDeletion` | 削除中の Workload と同じ name では、作れない(409)ことを確かめる。 タグを digest に直すのは Docker Hub への問い合わせなので、digest で指定して揺らぎをなくし、 止まるのに数秒かかる Workload にして、409 を確かめる間、確実に「削除中」にしておく。 |  |
| `TestWorkload_Scale` | count 0 で作ると stopped から始まり、台数を変えると増減し、0 で stopped に戻ることを確かめる。 ポートが無い Workload なので、Service が作られないことも確かめる。 |  |

## logger/src(5 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestIngest_EndToEnd` | 鍵の確認、1件の不正で同じ本文のほかの行が巻き込まれないこと、 パーティションが無い日の行をその場で作って書くことを、本物の DB で確かめる。 | 使う |
| `TestIngest_TwoLoggersCreateSamePartition` | 2台の logger が、無い日の行を同時に受けても、どちらも成功し、行が全部入ることを確かめる。 | 使う |
| `TestMaintenance_OnlyLeaderRunsAndKeepsRecentData` | 片付けがリーダーの1台だけで動き、 保存期間を過ぎた日だけが消え、先の日が作られ、消した Tenant のログだけが消えることを、本物の DB と配線で確かめる。 | 使う |
| `TestWire_RejectsInvalidSettings` | 起動の前に、鍵と保存期間と行の上限の間違いで止まることを確かめる。 DB には接続しない前に止まるので、DB が無くても確かめられる。 |  |
| `TestIsHealthcheck_Args` | healthcheck の引数だけがヘルスチェックとして扱われることを確かめる。 |  |

## logger/src/config(3 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestConfig_LoadRequired` | 秘密の値(接続文字列と鍵)が無ければ起動を止めることを確かめる。 秘密の値には既定値を持たせないため(conventions.md の「設定」)。 |  |
| `TestConfig_LoadDefaults` | 任意の値の既定が仕様(行 64KiB、保存 7 日、片付け 10 分)どおりであることを確かめる。 |  |
| `TestConfig_LoadInvalid` | 数や時間として読めない値を断ることを確かめる。 |  |

## logger/src/controller(13 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestIngestController_Auth` | 鍵が無いか違えば 401 で、本文を読まず、書きもしないことを確かめる。 |  |
| `TestIngestController_Status` | 本文の読み方ごとの応答の番号を確かめる(送り直して直るものは 5xx、直らないものは 4xx)。 |  |
| `TestIngestController_BodyReadFailure` | 本文の受信が切れた、時間切れになったときは 503 で、書かないことを確かめる (Fluent Bit は 4xx を送り直さずに捨てるので、直るものを 4xx にしてはいけない)。 |  |
| `TestIngestController_Busy` | 同時に処理する本文が上限に達していて、待っても空かなければ、本文を読まずに 503 を返し、終われば受け付けることを確かめる。 |  |
| `TestIngestController_Waits` | 枠が空くまで待った呼び出しを断らずに受け取り、待つ数が上限なら待たせずに断ることを確かめる。 すぐに断ると、一斉の送り直しで、いつまでも入らない行が出るため。 |  |
| `TestDecodeEntries_NoUpfrontAllocation` | 要素の多い本文を読んでも、要素の数だけ先に確保しないことを確かめる (16MiB の [1,1,...] で、ヒープが 2.7GB になったことがあるため)。読み込みの途中の山は、ここでは測れない。 |  |
| `TestIngestController_MalformedElement` | 読めない1件が、同じ本文のほかの行を巻き込まず、数えて捨てられることを確かめる。 |  |
| `TestIngestController_TooLarge` | 本文が 16MiB を超えたら 413 で、書かないことを確かめる。 |  |
| `TestIngestController_TooManyEntries` | 件数が上限ちょうどなら受け取り、1件でも超えたら 413 で書かないことを確かめる。 |  |
| `TestIngestController_NoContentInLogs` | 書けなかったときに、受け取った中身(利用者のログ)を、応答にも logger のログにも出さないことを確かめる。 |  |
| `TestHealthController_Handle` | DB に接続できれば 200、できなければ 503 で、認証は要らないことを確かめる。 |  |
| `TestRouter_NotFound` | 知らないパスが、決まった形の 404 になることを確かめる。 |  |
| `TestRefusalWarner_Refused` | 断ったことの警告が、最初は出て、1 分の間は出ず、1 分後に、その間の数をまとめて出ることを確かめる。 |  |

## logger/src/model(12 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestDay_Name` | 日から子の表の名前と範囲が、UTC の日付だけで決まることを確かめる。 |  |
| `TestDay_ParsePartitionName` | TestParsePartitionName は、日の形の名前だけを読み、それ以外を読まないことを確かめる。 |  |
| `TestEntryPolicy_BuildLabels` | ラベルがそろったものだけを受け取り、ID を UUID として確かめることを確かめる。 |  |
| `TestEntryPolicy_BuildNormalizes` | ID を小文字にし、時刻をマイクロ秒に切って UTC にすることを確かめる。 |  |
| `TestEntryPolicy_BuildTime` | 読めない時刻と先すぎる時刻を受け取った時刻にし、古すぎる時刻を捨てることを確かめる。 |  |
| `TestEntryPolicy_BuildMessage` | 行の切り詰めの境界と、文字の扱いを確かめる。 |  |
| `TestEntry_DropReason` | TestDropReason は、捨てた理由が、メトリクスの決まった値になることを確かめる。 |  |
| `TestNewEntryPolicy_Invalid` | 行の上限が 1 未満の決まりを作れないことを確かめる。 |  |
| `TestEntryPolicy_BuildPartial` | 続きの印(partial)が "true" のときだけ、続きがある行として扱うことを確かめる。 |  |
| `TestRetention_New` | TestNewRetention は、保存期間が 1 日未満を断ることを確かめる。 |  |
| `TestRetention_Expired` | 日の全部が期間より古いときだけ、期限切れになる境界を確かめる。 |  |
| `TestRetention_Keeps` | 保存期間の中で、受け付ける時刻より先でない日だけ、作ってよいことを確かめる。 |  |

## logger/src/repository(11 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestLogRepository_InsertMissingPartition` | パーティションが無い日の行は ErrPartitionMissing で、何も入らないことを確かめる。 | 使う |
| `TestLogRepository_Insert` | 作ったパーティションに、列の値がそのまま入り、xid と id が DB で決まることを確かめる。 | 使う |
| `TestLogRepository_InsertIsOneTransaction` | まとめて書く行の1つが CHECK に反したら、他の行も入らないことと、 失敗が「パーティションが無い」ことと取り違えられないことを確かめる(stream の CHECK も同じ SQLSTATE 23514 で返る)。 | 使う |
| `TestLogRepository_EnsurePartitionsConcurrent` | 複数の logger が同じ日の子の表を同時に作っても、どれも失敗しないことを確かめる。 | 使う |
| `TestLogRepository_ListPartitions` | 日の形の名前の子の表だけを返すことを確かめる(手で作った別の名前は、捨てる対象にしない)。 | 使う |
| `TestLogRepository_DropPartition` | 指定した日の行だけが消え、ほかの日の行は残ることを確かめる。 | 使う |
| `TestLogRepository_DropPartitionLockTimeout` | ほかがロックを持っていて待ちきれないとき、待ち続けずに false を返し、 親の表への書き込みを止めないことを確かめる。 | 使う |
| `TestLogRepository_OrphanedTenants` | tenants に無い Tenant の ID だけが、重複なく集まり、Tenant ごとに小さく分けて消えることを確かめる。 | 使う |
| `TestLogRepository_DatabaseTime` | DB の時刻が、いまに近いことを確かめる。 | 使う |
| `TestLogRepository_InsertAwkwardText` | 引用符、バックスラッシュ、カンマ、波括弧、改行、絵文字を含む本文と、続きの印が、そのまま入ることを確かめる。 配列の文字列表現にして渡すので、引用の誤りで本文が壊れたり、SQL に混ざったりしないことを見る。 | 使う |
| `TestLogRepository_InsertIsOneStatement` | 行の数によらず、1回の書き込みが INSERT 1回で、同じ文になることを確かめる。 | 使う |

## logger/src/service(14 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAuthService_Authenticate` | 同じ鍵だけが通ることを確かめる。 |  |
| `TestIngestService_Ingest` | 検証を通った行だけが1回で書かれ、捨てた理由と切った数が数えられることを確かめる。 |  |
| `TestIngestService_IngestAllDropped` | 書ける行が1つも無ければ、DB に触れずに成功することを確かめる。 |  |
| `TestIngestService_IngestCreatesMissingPartition` | パーティションが無ければ、保存期間の中の日だけを作って書き直すことを確かめる。 |  |
| `TestIngestService_IngestFailures` | 書けないときにエラーを返し、失敗を数えることを確かめる(Fluent Bit が送り直す)。 |  |
| `TestIngestService_MissingDays` | 作る日が、保存期間の中の日だけで、重複が無いことを確かめる。 期間を過ぎた日を作ると、捨てたはずのパーティションが戻ってしまうため(検証は通った行でも、書くまでの間に期間が過ぎる場合に備える)。 |  |
| `TestPartitionStep_Run` | 今日から 2 日先までを作るよう頼むことを確かめる。 |  |
| `TestExpireStep_Run` | 保存期間を過ぎた日だけを捨て、今日と先の日は捨てないことを確かめる。 |  |
| `TestExpireStep_RunSkipsLockedAndFails` | ロックを取れない日を次の回に回し、DB のエラーは返すことを確かめる。 |  |
| `TestOrphanStep_Run` | Tenant ごとに、上限に満たなくなるまで消し、全部の Tenant を消し終えるまで続けることを確かめる。 |  |
| `TestOrphanStep_Budget` | 時間の上限になったら、エラーにせず止まり、次の回に回すことを確かめる。 |  |
| `TestExpireStep_ClockSkew` | DB の時計と 5 分より違うときは、古くても捨てずに終わり、近ければ捨てることを確かめる。 |  |
| `TestSteps_Names` | 仕事の名前が、トレースとログで区別できる決まった名前であることを確かめる。 |  |
| `TestIngestMetrics_Record` | TestIngestMetrics は、受け取りのメトリクスが、決めた名前で、捨てた理由だけをラベルにして出ることを確かめる。 |  |

## migrate/migration(3 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestMigration_UpIsIdempotent` | ひな形から作ったデータベースは適用済みなので、もう一度 Up しても何も起きず、テーブルも残っている。 | 使う |
| `TestMigration_ClusterTableHasOneRow` | cluster テーブルは1行だけ。2行目(ID が 1 以外)は CHECK 制約で断られる。 | 使う |
| `TestMigration_WorkloadConstraints` | workloads の制約(name の形、type の組み合わせ、一意)は、アプリを通さなくても DB が守る。 | 使う |

## migrate/src/cluster(1 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestClient_KubernetesVersion` | (コメント無し。名前のとおり) |  |

## migrate/src/config(1 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestConfig_LoadRequiresDatabaseURL` | 接続文字列が無ければ起動を止めることを確かめる。 秘密の値で既定値を持たせないため、無いまま動き出さないようにする(conventions.md の「設定」)。 |  |

## migrate/src/model(3 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestKubernetesVersion_New` | (コメント無し。名前のとおり) |  |
| `TestKubernetesVersion_CheckSupported` | (コメント無し。名前のとおり) |  |
| `TestKubernetesVersion_ErrorMessage` | (コメント無し。名前のとおり) |  |

## migrate/src/repository(1 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestClusterRepository_RecordIfEmpty` | (コメント無し。名前のとおり) | 使う |

## migrate/src/service(2 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestMigrateService_Run` | (コメント無し。名前のとおり) |  |
| `TestMigrateService_VersionCheck` | Kubernetes のバージョンの確認が他の手順より先に行われることを確かめる。 |  |

## reconciler/src(3 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestVerifyCluster_Result` | ヘルスチェックと起動時の確認の結果(成功か失敗か)が、 クラスタの ID と DB の記録の照合で決まることを確かめる。 |  |
| `TestIsHealthcheck_Args` | healthcheck の引数のときだけ true になることを確かめる。 |  |
| `TestHealthcheck_WithoutTelemetry` | ヘルスチェックのときだけ、監視のデータを送らない設定になることを確かめる。 ヘルスチェックのプロセスが、動いているリーダーと同じ名前で gauge の 0 を送り、値を乱さないため。 |  |

## reconciler/src/cluster(85 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIKeyManifest_Golden` | API への通信の許可の形を確かめる。 |  |
| `TestAPIKeyManifest_Pod` | 鍵のある版の Pod にだけ、環境変数とラベルが付き、値は Secret の参照になることを確かめる。 |  |
| `TestClient_ApplyWorkloadAPIKey` | 鍵の Secret を Pod より先に作ることと、鍵を作り直せなければ台数を増やさないことを確かめる。 |  |
| `TestClient_DeleteConfigAPIKey` | job の片付けで、鍵の Secret も消すことを確かめる。 |  |
| `TestClient_ListManaged` | 印の付いたものだけを、種類ごとの ID と一緒に返し、持ち主のあるものと消えている途中のものを除くことを確かめる。 |  |
| `TestClient_DeleteManaged` | すべての種類を、UID を条件に消すことを確かめる。 |  |
| `TestClient_DeleteOldVersion` | 反映で作ったのと同じ名前のものを消すことと、Deployment が無いときと別のもののときを確かめる。 |  |
| `TestJobManifest_Golden` | Job の形(止めた状態、やり直し、時間の上限、隔離の設定)を確かめる。 |  |
| `TestClient_ApplyJob` | 作る順番(止めて作る、設定、始めた記録、動かす)と、途中から続けることを確かめる。 |  |
| `TestClient_ApplyJobGuards` | 始めた後に Job が無い場合、始めてはいけない場合、他のものがある場合を確かめる。 |  |
| `TestClient_DeleteJob` | 消すことと、もう無いときに true を返すことを確かめる。 |  |
| `TestRouteClient_Manifest` | Ingress の形を確かめる。`/` の Route は、前方一致の1つだけになる。 |  |
| `TestRouteClient_ApplyRoute` | 同じなら書かず、付け替えと手での変更を直し、Kubernetes が足した種類とほかの注釈を残すことを確かめる。 |  |
| `TestRouteClient_Guards` | 消された Route の入口を開けないこと、持ち主の違うものに触らないこと、削除を確かめる。 |  |
| `TestRouteClient_CreateRace` | 作る間に削除が受け付けられていたら、作った入口を残さないことを確かめる。 |  |
| `TestRouteClient_ExposedPort` | 版の切り替えの途中に、Service に残っている前の版の番号へ向けることを確かめる。 |  |
| `TestClient_DeleteWorkloadRouted` | Ingress がまだ指している Workload は消さず、向け先が変わったら消すことを確かめる。 |  |
| `TestTenantManifest_Golden` | 3つの manifest が正解のファイルと一致することを確かめる。 |  |
| `TestTenantManifest_Labels` | すべての manifest に、実行基盤の印と Tenant の ID のラベルが付くことを確かめる。 |  |
| `TestManifest_Hash` | 同じ入力なら同じハッシュ、違う入力なら違うハッシュになることを確かめる。 |  |
| `TestClient_ApplyCreate` | 何も無いところから、3つを namespace を先に作ることを確かめる。 |  |
| `TestClient_ApplyIdempotent` | 同じ入力なら2回目は何も書かないことを確かめる。 |  |
| `TestClient_ApplyReplace` | 上限を変えると ResourceQuota だけを update で置き換え、patch を使わないことを確かめる。 |  |
| `TestClient_ApplyReplaceNetworkPolicy` | 塞ぐ範囲を変えると NetworkPolicy だけを update で置き換えることを確かめる。 |  |
| `TestClient_ApplyRepairsTamperedSpec` | 注釈のハッシュを残したまま中身を書き換えられても、元に戻すことを確かめる。 |  |
| `TestClient_ApplyRestoresNamespaceLabels` | namespace の Pod Security のラベルを書き換えられても、置き換えて元に戻し、他のラベルは残すことを確かめる。 |  |
| `TestClient_ApplyErrors` | 失敗の扱いを確かめる。 |  |
| `TestClient_Delete` | namespace の削除の安全策を確かめる。 |  |
| `TestClient_ApplyRestoresLabelsWithSameHash` | 注釈のハッシュが同じままでも、namespace のラベル(Pod Security)が 手で外されたり変えられたりしたら、戻すことを確かめる。ハッシュだけを見ると、注釈を触らない変更に気づけないため。 |  |
| `TestClient_TwoLeaders` | リーダーが2台重なり、同じ Deployment を同時に置き換えても、後から書いた方が失敗し、先の結果を上書きしないことを確かめる。 |  |
| `TestVolumeClient_ApplyVolume` | PVC の形(専有と共有、ストレージクラス)、増やすだけであることを確かめる。 |  |
| `TestVolumeClient_ApplyVolumeRefused` | 増やすのを断られたら、理由を注釈に残すことを確かめる。 |  |
| `TestVolumeClient_Guards` | 行が無いとき、他のものがあるとき、削除を確かめる。 |  |
| `TestClient_ApplyWorkloadRestoresTamper` | 手で変えられた項目を、注釈のハッシュが同じでも元に戻すことを確かめる。 |  |
| `TestClient_ApplyWorkloadNoSpuriousUpdate` | Kubernetes が埋める項目(既定値、status)があっても、更新し続けないことを確かめる。 |  |
| `TestClient_ApplyWorkloadRestoresService` | 手で変えられた Service(type、持ち主、externalIPs、nodePort)を戻すことを確かめる。 |  |
| `TestClient_ApplyWorkloadRecreatesConfig` | ConfigMap だけが消されたとき、台数がそろうまでの回で作り直すことを確かめる。 |  |
| `TestClient_ApplyWorkloadDecryptFailure` | 復号の失敗が、中身を作らない回を止めず、作る回だけを止めることを確かめる。 |  |
| `TestClient_ApplyWorkloadConfigRetryFailure` | ハッシュが変わっていない回(台数が足りないので作り直しを試すだけ)では、 復号に失敗しても、台数、手で変えられた項目、Service の反映を続け、失敗は最後に返すことを確かめる。 |  |
| `TestClient_ApplyWorkloadRecreatesConfigDuringRollout` | 入れ替えが終わるまでは、古い Pod が台数分そろっていても、 消えた新しい版の ConfigMap と Secret を作り直し、終わったら試さないことを確かめる。 |  |
| `TestWorkloadManifest_Golden` | Deployment、ConfigMap、Secret、Service が正解のファイルと一致することを確かめる。 作り方を変えると正解のファイルも変わるので、変更が差分として見える(manifest のハッシュも変わるため)。 |  |
| `TestWorkloadManifest_Pod` | Pod の安全の設定と値の渡し方の決まりを確かめる(正解のファイルとは別に、決まりそのものを見る)。 |  |
| `TestWorkloadManifest_Values` | env と files が、並び順のまま、値を直接書かない参照で渡ることを確かめる。 |  |
| `TestWorkloadManifest_Container` | ポートの名前と、CPU、メモリ、一時的なディスクの決まりを確かめる。 |  |
| `TestWorkloadManifest_NoConfigWhenEmpty` | 中身が無ければ ConfigMap と Secret と Service を作らないことを確かめる。 |  |
| `TestWorkloadManifest_Labels` | Workload のものすべてに、実行基盤の印と ID のラベルが付き、Pod には版も付くことを確かめる。 |  |
| `TestWorkloadManifest_Hash` | 同じ入力なら同じハッシュ、中身が変われば違うハッシュになることを確かめる。 |  |
| `TestDeploymentManifest_Mounts` | PVC のマウントと、専有のときだけ Recreate になることを確かめる。 |  |
| `TestDeploymentManifest_KeepExclusive` | Volume を使っていた版からの置き換えだけを Recreate にすることを確かめる。 |  |
| `TestClient_Outdated` | 注釈のハッシュが違うときだけ、置き換えが要ると返し、入れ替えが終わったかを Deployment の様子で返すことを確かめる。 |  |
| `TestProbe_Manifest` | 確認の種類ごとの probe(http、tcp、command)と、省いたときの形を確かめる。 |  |
| `TestProbe_ManifestTCP` | tcp の確認が、ポートの番号だけの probe になることを確かめる。 |  |
| `TestProbe_ManifestCommand` | command の確認で、$ が $$ になることを確かめる。 |  |
| `TestWorkloadManifest_RestartAnnotation` | 再起動を指示した回数が Pod のひな形の注釈になり、変わるとハッシュも変わることを確かめる。 |  |
| `TestClient_ApplyWorkloadRestart` | 再起動の回数が変わると Deployment が置き換わり、ひな形の注釈が新しい値になることを確かめる。 同じ回数のままなら書かない。 |  |
| `TestClient_ApplyWorkloadRestoresProbes` | 確認が手で足された、外された、変えられたときに、元に戻すことを確かめる。 |  |
| `TestClient_ApplyWorkloadReplaceVersion` | 置き換えが読み直した resourceVersion を持ち、他の変更と競ったときの扱いを確かめる。 |  |
| `TestClient_ApplyWorkloadReplaceIdentity` | 判断の後で Deployment が作り直された、または spec を変えられたとき、置き換えないことを確かめる。 |  |
| `TestClient_ApplyWorkloadConfigFailure` | ConfigMap か Secret の作成に失敗したら、置き換えずに止まり、次の回で完了することを確かめる。 |  |
| `TestClient_ApplyWorkloadRuntimeClass` | Client に渡した RuntimeClass が、作る Deployment と置き換える Deployment の両方に入ることを確かめる。 |  |
| `TestClient_ApplyWorkloadReplaceTemplate` | 置き換えが Pod のひな形と Service の selector を、あるべき姿にすることを確かめる。 |  |
| `TestClient_ApplyWorkloadSelectorKept` | 置き換えで selector を変えない(変えると Kubernetes が拒むため)ことを確かめる。 |  |
| `TestClient_ApplyWorkloadAlreadyExists` | 作ろうとした瞬間に同じ名前のものが作られていたとき、持ち主を確かめることを確かめる。 |  |
| `TestClient_ApplyWorkloadServiceRollout` | ポートを変えるデプロイの間は今のポートも残し、入れ替えが終わってから新しい版だけにすることを確かめる。 |  |
| `TestClient_ApplyWorkloadServiceRepair` | 入れ替えの間でも、手で変えられた Service を直すことを確かめる。 |  |
| `TestPortKey_RolloutPorts` | 新しい版のポートに、新しい版に無い古いポートだけを足し、名前と targetPort が番号の名前になることを確かめる。 |  |
| `TestClient_ApplyWorkloadRemovesService` | ポートの無い版になったら、入れ替えが終わってから、この Workload の Service だけを、 UID と resourceVersion を条件に消すことを確かめる。 |  |
| `TestClient_ApplyWorkloadKeepsForeignService` | この Workload のものでない Service を消さないことを確かめる。 |  |
| `TestClient_ApplyWorkloadNoServiceToRemove` | 消す Service が無ければ、削除を呼ばないことを確かめる。 |  |
| `TestClient_ApplyWorkloadServingPorts` | 失敗が続いても、最後に入れ替えが終わった版のポートを注釈に持ち続けることを確かめる。 |  |
| `TestClient_ApplyWorkloadServingCarry` | 入れ替えが終わった後、台数だけの変更、壊れた注釈、0 台のときの注釈の扱いを確かめる。 |  |
| `TestClient_ApplyWorkloadScaleUpFromZero` | 0 台から増やす前に、ConfigMap と Secret を作り、作れなければ台数を増やさないことを確かめる。 |  |
| `TestClient_ApplyWorkloadRecordsServing` | 入れ替えが終わったのを見た回に、その版のポートを注釈に、1 版につき 1 回だけ記録することを確かめる。 |  |
| `TestClient_ApplyWorkloadRecordsEmptyServing` | ポートの無い版が終わったら、空の注釈で記録することを確かめる。 |  |
| `TestClient_ApplyWorkloadRecordsConflict` | 注釈の更新が Conflict でも失敗にしないことを確かめる。 |  |
| `TestClient_ApplyWorkloadCreate` | 何も無いところから、作る順番(replicas 0 の Deployment、ConfigMap と Secret、Service、置き換え)になることを確かめる。 |  |
| `TestClient_ApplyWorkloadIdempotent` | 同じ入力なら2回目は何も書かない(ConfigMap と Secret を作り直そうとしない)ことを確かめる。 |  |
| `TestClient_ApplyWorkloadResume` | 途中で落ちた後(replicas 0、ハッシュ無しの Deployment だけがある)の次の回で、続きができることを確かめる。 |  |
| `TestClient_ApplyWorkloadResumeStopped` | count 0 の Workload でも、ハッシュが無い Deployment を完成させる(replicas が同じでも、反映済みとみなさない)ことを確かめる。 |  |
| `TestClient_ApplyWorkloadReplace` | 台数とハッシュが違うとき(台数の変更と、手で変えられた replicas)に、置き換えて元に戻すことを確かめる。 |  |
| `TestClient_ApplyWorkloadErrors` | 失敗の扱い(Conflict、AlreadyExists、作る前の確認、持ち主の違うもの)を確かめる。 |  |
| `TestClient_ApplyWorkloadReplaceGuard` | 置き換える直前に、判断に使った行のままかを確かめることを確かめる。 |  |
| `TestClient_ApplyWorkloadForeign` | 同じ名前でも workload-id の違うものには触らず、失敗を返すことを確かめる。 |  |
| `TestClient_ApplyWorkloadService` | Service の中身が違えば update で直し、Kubernetes が埋める項目では更新しないことを確かめる。 |  |
| `TestClient_DeleteWorkload` | Foreground で、UID を条件に消すことと、無ければ何もしないこと、持ち主が違えば消さないことを確かめる。 |  |

## reconciler/src/config(7 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestConfig_LoadRequiresDatabaseURL` | 接続文字列が無ければ起動を止めることを確かめる。 秘密の値で既定値を持たせないため、無いまま動き出さないようにする(conventions.md の「設定」)。 |  |
| `TestConfig_LoadNetworkRules` | 通信の制限に使う2つの環境変数が必須で、形が正しいことを確かめる。 クラスタごとに値が違うので、既定値に頼って穴が開かないよう、無ければ起動を止める(dev-docs/concepts.md の「Tenant」)。 |  |
| `TestConfig_LoadSecretAndRuntime` | 秘密の値の鍵が必須で既定値が無いことと、RuntimeClass は空でもよいことを確かめる。 鍵が無いまま動くと、秘密の値を復号できず、Workload が作れないため(conventions.md の「設定」)。 |  |
| `TestConfig_MaxPodsPerTenant` | Tenant の Pod の数の上限が、既定 50 で、環境変数で変えられ、不正な値は断ることを確かめる。 |  |
| `TestConfig_LoadAPIAccess` | Workload から API への行き方が必須で、形が正しいことを確かめる。 |  |
| `TestConfig_LoadAPINamespace` | API の宛先を、namespace か範囲の、ちょうど1つで指定することを確かめる。 |  |
| `TestConfig_LoadCleanup` | 片付けの既定値と、不正な値を断ることを確かめる。 |  |

## reconciler/src/model(16 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIAccess_New` | URL のポートの決まりと、形の違うものを断ることを確かめる。 |  |
| `TestManagedObject_Identified` | ラベルが UUID でないものを、行をたどれないとみなすことを確かめる。 |  |
| `TestExistingIDs_Has` | 種類ごとに、対応する表の ID だけを見ることを確かめる。 |  |
| `TestJobRecord_Action` | job に行うことの決め方と、片付けまでの 30 秒の端を確かめる。 |  |
| `TestWorkloadRecord_RestoreProbes` | 実際に使う readiness と liveness の決め方(省いたときの確認、番号への置き換え、ポートが無いとき)を確かめる。 |  |
| `TestWorkloadRecord_RestoreProbesExplicit` | 書かれた確認の変換と、指すポートが無いときの失敗を確かめる。 |  |
| `TestRoute_ServicePort` | 切り替えの途中は、Service に残っている前の版の番号を先に使い、http でないポートを使わないことを確かめる。 |  |
| `TestRoute_Priority` | path の長い方が大きくなることを確かめる。 |  |
| `TestSpecRecord_Fingerprint` | 指紋が、8 桁の 16 進数で、読むたびに同じで、版、作った時刻、env、files が変われば変わることを確かめる。 |  |
| `TestSpecRecord_FingerprintIgnoresOtherFields` | イメージやポートなどほかの項目が変わっても指紋が変わらないことを確かめる。 後の段階で Spec に項目を足しても、動いている Workload の ConfigMap と Secret の名前が変わらないようにするため。 |  |
| `TestNetworkRules_New` | 通信の制限の決まりの検証を確かめる。 |  |
| `TestTenant_Namespace` | namespace が ID から作られることを確かめる。 |  |
| `TestWorkloadRecord_Action` | Tenant と Workload の状態から、この回に行うことが決まることを確かめる。 |  |
| `TestWorkloadRecord_Restore` | Restore が秘密の値を復号せずに暗号文のまま持つことと、秘密でない値の取り出しを確かめる。 |  |
| `TestWorkload_OpenSecrets` | 復号した Workload が返ることと、失敗の扱い、元の Workload を変えないことを確かめる。 |  |
| `TestWorkloadRecord_RestoreFailures` | Spec が無いとき、読めなかったとき、値が無いときに失敗することを確かめる。 |  |

## reconciler/src/repository(15 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIKeyRepository_Create` | 使える鍵が版ごとに1つだけできることと、使えなくなった後は新しく作れることを確かめる。 | 使う |
| `TestWorkloadRepository_ListPermissions` | api_permissions の有無を読むことを確かめる。 | 使う |
| `TestCleanupRepository_OldVersions` | 残す版、今の版、反映の途中、鍵の残る版を片付けず、名前の指紋が反映のときと同じになることを確かめる。 | 使う |
| `TestCleanupRepository_Pages` | 読めない版があっても、続きの位置から後ろの版をすべて返すことを確かめる。 | 使う |
| `TestCleanupRepository_ExistingIDs` | 削除を受け付けた行も、あるものとして返すことを確かめる。 | 使う |
| `TestWorkloadRepository_Jobs` | job の読み込みと、始めた記録(最初の時刻を残す。削除中と記録済みは始めない)を確かめる。 | 使う |
| `TestManifestMigrationRepository_MarkFailed` | degraded と理由を書くことと、後から変えられた行を変えないこと、反映が終わったかを読めることを確かめる。 | 使う |
| `TestRouteRepository_List` | 向け先の、反映し終わった版と今の版のポートを分けて読むことと、削除中は作らないことを確かめる。 | 使う |
| `TestTenantRepository_List` | 行を、上限と削除の受け付けごと読めることと、何も書かないことを確かめる。 | 使う |
| `TestVolumeRepository_List` | Tenant の状態つきで読むことと、削除中は作らないことを確かめる。 | 使う |
| `TestWorkloadRepository_List` | Spec と Tenant の状態を結合して読めることと、job を読まないこと、壊れた Spec が他を巻き込まないことを確かめる。 | 使う |
| `TestWorkloadRepository_ListHealthCheck` | health_check と restart_generation を読めることと、省いたヘルスチェック(NULL)が nil になることを確かめる。 | 使う |
| `TestWorkloadRepository_Wanted` | 作る前と置き換える前の確認が、行の消去、Workload と Tenant の削除の受け付け、generation の違いで false になることを確かめる。 | 使う |
| `TestWorkloadRepository_ListTenantCreating` | status が creating の Tenant(と NULL)の Workload を、反映の対象にしないことを確かめる。 | 使う |
| `TestWorkloadRepository_ListCurrentVersion` | 版が2つある Workload で、今の版(spec_version)の Spec を読むことを確かめる。 | 使う |

## reconciler/src/service(20 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIKeyIssuer_Issue` | 同じ鍵を渡し直すこと、作るのが重なったら勝った方を使うこと、ハッシュが合わなければ鍵を持たないことを確かめる。 |  |
| `TestSecretSource_Restore` | api_permissions のある版だけに鍵を付け、用意できなければ失敗にすることを確かめる。 |  |
| `TestCleanupStep_Orphans` | クラスタを先に読むこと、行の無いものだけを消すこと、ID の無いものと読めないときは消さないことを確かめる。 |  |
| `TestCleanupStep_OldVersions` | Kubernetes のものを先に消し、消せなければ行を残すことを確かめる。 |  |
| `TestCleanupStep_Pages` | 失敗するものがあっても後ろのページへ進み、1回に見る数を超えた分は、次の回に続きから見ることを確かめる。 |  |
| `TestCleanupStep_Reused` | 一覧の後に今の版へ戻った版の ConfigMap を消さないことを確かめる。 |  |
| `TestCleanupStep_Interval` | 間隔が過ぎるまで何もしないことを確かめる。 |  |
| `TestJobStep_Run` | 実行と片付けの呼び分けと、片付いた job を問い合わせ直さないことを確かめる。 |  |
| `TestManifestMigration_ShortTimeout` | 下限より短い期限の版でも、下限までは待つことを確かめる。 |  |
| `TestManifestMigration_Run` | 置き換える対象、同時の数、失敗の記録と、残りが続くことを確かめる。 |  |
| `TestManifestMigration_Parallel` | 一度に置き換える数を超えないことを確かめる。 |  |
| `TestManifestMigration_Stopped` | 止められたら失敗と記録せずにエラーを返すことと、一覧を読めなければ失敗することを確かめる。 |  |
| `TestRouteStep_Run` | 状態ごとの呼び分けと、1つの失敗で他を止めないことを確かめる。 |  |
| `TestTenantStep_Run` | Tenant を作る・消す手順と、失敗の扱いを確かめる。 |  |
| `TestTenantStep_RunRecordsFailures` | Tenant の失敗が、WorkloadStep に渡す記録に残ることを確かめる。 |  |
| `TestVolumeStep_Run` | 状態ごとの呼び分けと、1つの失敗で他を止めないことを確かめる。 |  |
| `TestWorkloadStep_Run` | 反映する・消す・飛ばす手順と、失敗の扱いを確かめる。 |  |
| `TestWorkloadStep_RunDecryptFailure` | 復号の失敗が、その Workload だけの失敗になり、削除は復号に頼らないことを確かめる。 |  |
| `TestWorkloadStep_RunTenantFailed` | 同じ回に Tenant の反映が失敗した Tenant の Workload を、反映も削除もしないことを確かめる。 |  |
| `TestTenantResults_FailedAndReset` | 失敗の記録と、回ごとの初期化を確かめる。 |  |

## runner/src(10 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPI_DeployRoundTrip` | 本物の暗号化の道具で、作成した版の秘密の値を、デプロイの比較が復号できること (同じ中身なら版が増えず、違えば増え、新しい版の暗号文が新しい版の置き場所に結び付くこと)と、 どの場合も応答とログに値が出ないことを確かめる。 |  |
| `TestAPI_DeploySecretsNeverLeak` | 秘密の値を含むデプロイが、入力の不正、イメージの失敗のどれになっても、応答にもログにも値が出ないことを確かめる。 |  |
| `TestAPI_DeployUndecryptable` | 今の版の秘密の値を、暗号化したときと違う鍵でしか復号できないとき、 同じ中身でも新しい版ができ、警告が出ても、応答にもログにも値が出ないことを確かめる。 |  |
| `TestAPI_RollbackInternalAddress` | 巻き戻しの応答の internal_address が、戻した先の版のポートの有無になることを確かめる。 ポートの無い版に戻すと null、ポートのある版に戻すと値が入る。 |  |
| `TestAPI_SecretsNeverLeak` | 秘密の値を含む要求が、成功、入力の不正(400)、レジストリの失敗(502)、内部の失敗(500)のどれになっても、 応答にもログにも値が出ないことを確かめる。controller から service、model までを本物でつないで確かめる。 |  |
| `TestAPI_ValueRequired` | env の value と files の content が、省略と null で 400(項目の場所つき)になり、空文字は通ることを、 controller から model まで通して確かめる。 |  |
| `TestHealthcheck_Status` | (コメント無し。名前のとおり) |  |
| `TestHealthcheck_Unreachable` | (コメント無し。名前のとおり) |  |
| `TestIsHealthcheck_Args` | (コメント無し。名前のとおり) |  |
| `TestWire_IsFollow` | 追尾の呼び出しの見分け方を確かめる。 |  |

## runner/src/base/web(2 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestRequest_DecodeJSON` | (コメント無し。名前のとおり) |  |
| `TestWriteJSON_NoHTMLEscape` | 応答の JSON が、<、>、& を < などに変えず、書かれた文字のまま返すことを確かめる。 Spec の env と files の値は、利用者が書いた文字のまま返したいため。 |  |

## runner/src/cluster(8 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestInstanceCluster_List` | Pod の各状態から Instance の state と last_error を作り、別の Workload の Pod を含めないことを確かめる。 |  |
| `TestInstanceCluster_ListSelector` | Kubernetes に渡す選択に、managed-by と workload-id の両方が入ることを確かめる。 |  |
| `TestInstanceCluster_ListSorted` | Kubernetes が逆の順で返しても、名前の順に並べることを確かめる。 |  |
| `TestInstanceCluster_LastError` | 今終わっている終了(State)を前回のもの(LastTerminationState)より先に使い、 正常な待ち(ContainerCreating)を入れないことを確かめる。 |  |
| `TestInstanceCluster_TranslatePhase` | Pod の phase が model の言葉になり、知らない値は unknown になることを確かめる。 |  |
| `TestInstanceCluster_ListOtherNamespace` | 別の Tenant の namespace の Pod を読まないことを確かめる。 |  |
| `TestInstanceCluster_ListFailure` | Kubernetes の失敗が ErrClusterUnavailable になり、元のエラーの中身は応答に使われないことを確かめる。 |  |
| `TestInstanceCluster_ListReadOnly` | 読むだけで、書き込みの操作をしないことを確かめる。 |  |

## runner/src/config(8 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestConfig_LoadRequiresSecrets` | 接続文字列と鍵が無ければ起動を止めることを確かめる。 どちらも秘密の値で既定値を持たせないため、無いまま動き出さないようにする(conventions.md の「設定」)。 |  |
| `TestConfig_DefaultQuota` | Tenant の上限の既定値と、環境変数での変更、不正な値の拒否を確かめる。 |  |
| `TestConfig_Limits` | 指定できる値の上限の既定値と、環境変数での変更を確かめる。 |  |
| `TestConfig_LimitsInvalid` | 上限の環境変数の不正な値(数でない、0 以下、int32 を超える)を、名前を出して断ることを確かめる。 |  |
| `TestConfig_ClusterDomain` | CLUSTER_DOMAIN の既定と、不正な値を名前を出して断ることを確かめる。 |  |
| `TestConfig_RegistryAllowedCIDRs` | REGISTRY_ALLOWED_CIDRS の既定(空)、読み込み、不正な値で起動を止めることを確かめる。 |  |
| `TestConfig_MemoryLimitBelowMinimum` | MAX_MEMORY_MIB が 16 未満なら起動を止めることを確かめる。 16 未満の上限では、どんな値も通らず、省いた項目の既定値(上限の値)でもコンテナが起動できないため。 |  |
| `TestConfig_DeployTimeoutLimitBelowMinimum` | MAX_DEPLOY_TIMEOUT_SECONDS が 30 未満なら起動を止めることを確かめる。 30 未満の上限では、省いた項目の既定値(上限の値)でも、必ず時間切れになるため。 |  |

## runner/src/controller(42 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAccess_WorkloadKeyRoutes` | Workload の鍵で使える API が決めたものだけで、それぞれ正しい操作の権限を確かめることを見る。 |  |
| `TestAccess_ListFiltered` | 一覧が、読める name だけに絞られることを確かめる。 |  |
| `TestAccess_Limits` | 回数の制限が Workload の鍵だけに効き、認証を通らない鍵は数えないこと、DB の失敗を 401 にしないことを確かめる。 |  |
| `TestAccess_FollowLimit` | 追尾の枠を、終わったら返し、上限なら 429 にすることを確かめる。 |  |
| `TestWorkloadController_Deploy` | デプロイの本文(Spec そのもの)が service の入力になり、202 と Workload を返すことを確かめる。 |  |
| `TestWorkloadController_DeployRejects` | デプロイの本文とエラーが、番号と code と項目の場所(spec. なし)に対応することを確かめる。 |  |
| `TestWorkloadController_Restart` | 再起動が 202 を返し、エラーが番号と code に対応することを確かめる。 |  |
| `TestWorkloadController_Rollback` | 巻き戻しの本文(version)が service に渡り、エラーが番号と code に対応することを確かめる。 |  |
| `TestWorkloadController_DeployHealthCheck` | ヘルスチェックの本文が model の入力になり、null と {} は省略として渡ることを確かめる。 |  |
| `TestNewSpecResponse_HealthCheck` | 応答が、省いた確認を出さず、種類で使わない項目を出さないことを確かめる。 |  |
| `TestHistoryController_List` | 条件の受け渡し、応答の形、エラーの番号を確かめる。 |  |
| `TestLogController_Follow` | SSE の形、サーバーの期限を超えて送れること、始める前のエラーを確かめる。 |  |
| `TestLogController_FollowHead` | HEAD では追尾を始めないことを確かめる。 |  |
| `TestLogController_List` | クエリの受け渡し、応答の形、エラーの番号を確かめる。 |  |
| `TestRouteController_API` | 各 API の番号と応答の形、エラーの code を確かめる。 |  |
| `TestRouteController_WorkloadConflicts` | Route のために断った Workload の操作の code を確かめる。 |  |
| `TestRouter_Healthz` | (コメント無し。名前のとおり) |  |
| `TestRouter_APIRequiresAuth` | (コメント無し。名前のとおり) |  |
| `TestRouter_UnknownPathOutsideAPI` | (コメント無し。名前のとおり) |  |
| `TestTenantController_Create` | 作成の入力と出力を確かめる。 |  |
| `TestTenantController_CreateRejects` | 作成の入力が不正なときの断り方を確かめる。 |  |
| `TestTenantController_Get` | 取得と、ID の形の確認を確かめる。 |  |
| `TestTenantController_Update` | 変更の入力と、削除中の 409 を確かめる。 |  |
| `TestTenantController_Delete` | 削除を確かめる。 |  |
| `TestTenantController_List` | 一覧の limit と cursor を確かめる。 |  |
| `TestTenantController_ListRejects` | 一覧の limit と cursor が不正なときの断り方を確かめる。 |  |
| `TestTenantController_Auth` | Tenant の API にも既存の認証が効くことを確かめる。 |  |
| `TestWorkloadController_SpecVersionRange` | 版が int32 の範囲の外(DB の問い合わせが失敗する値)でも、500 でなく 404 になることを確かめる。 |  |
| `TestWorkloadController_SpecListLimit` | Spec の一覧の limit が 1 以上 20 以下で、既定が 10 であることを確かめる。 |  |
| `TestWorkloadController_SpecCursorRejected` | Spec の一覧の cursor の不正が 500 でなく 400 になることを確かめる。 |  |
| `TestWorkloadController_DetailsCapped` | 不正な項目が多くても、details は 100 件までで、切ったことを知らせることを確かめる。 |  |
| `TestRequest_TypeErrorNoGoNames` | 型の違いの応答に、Go の型の名前(controller.specRequest など)が出ないことを確かめる。 |  |
| `TestWorkloadController_Create` | 作成の入力と出力を確かめる。 |  |
| `TestWorkloadController_CreateUnsupportedGiven` | まだ使えない項目が、受け取った上で model に渡ることを確かめる(知らない項目として断らない)。 |  |
| `TestWorkloadController_CreateRejects` | 本文の不正と、service のエラーが、番号と code に対応することを確かめる。 |  |
| `TestWorkloadController_RequiresValidIDs` | 形の違う ID と、JSON でない本文を断ることを確かめる。 |  |
| `TestWorkloadController_GetScaleDelete` | 取得、台数の変更、削除の入出力とエラーの対応を確かめる。 |  |
| `TestWorkloadController_List` | 一覧の limit と cursor が service に渡り、続きの cursor が返ることを確かめる。 |  |
| `TestWorkloadController_SecretsNeverReturned` | Spec の応答に、秘密の値が入らず、secret の印だけが入ることを確かめる。 |  |
| `TestWorkloadController_SpecList` | Spec の一覧の cursor と、エラーの対応を確かめる。 |  |
| `TestInstanceController_List` | Instance の一覧と、Kubernetes に届かないときの 503 を確かめる。 |  |
| `TestWorkloadController_RequiresAuth` | Workload の API も、鍵が無ければ 401 になることを確かめる。 |  |

## runner/src/crosstest(4 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestMount_Dedicated` | 保存と読み出し、専有の決まり、使っている間の削除、終わった job を数えないことを確かめる。 | 使う |
| `TestMount_RollbackToDeletedVolume` | 消した Volume を使う版に戻せず、同じ name で作り直すと戻せることを確かめる。 | 使う |
| `TestMount_Concurrent` | 同時に作っても、専有の Volume は1つの Workload だけが使うことを確かめる。 | 使う |
| `TestMount_Unsettled` | 反映が終わらないまま切り替えられた途中の版の Volume も、 今の版への反映が終わるまで、使用中とみなすことを確かめる。 | 使う |

## runner/src/model(89 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestClusterDomain_New` | DNS の名前の形だけを受け付けることを確かめる。 |  |
| `TestDeployState_NextVersion` | 新しい版の番号が、一番大きい版 + 1 になる(今の版ではない)ことを確かめる。 |  |
| `TestWorkload_Deploy` | デプロイが版と generation とポートの有無を変え、削除中なら断ることを確かめる。 |  |
| `TestWorkload_Rollback` | 巻き戻しが版だけを切り替え、同じ版なら何も変えず、無い版と削除中を断ることを確かめる。 |  |
| `TestNewSpec_HealthCheck` | ヘルスチェックの値の決まり(種類ごとの必須と余分、無いポート、udp のポート、範囲の端)を確かめる。 |  |
| `TestNewSpec_HealthCheckDefaults` | 確認の数の項目を省くと既定値が入り、省いた確認は省いたままになることを確かめる。 |  |
| `TestNewSpec_HealthCheckCommandSize` | ヘルスチェックの command が、command と args の上限(個数と大きさ)に足して数えられることを確かめる。 |  |
| `TestSpec_SameContentHealthCheck` | ヘルスチェックの比べ方(省略と明示、実際に使う確認どうし)を確かめる。 |  |
| `TestSpec_HealthCheckPortOrder` | readiness を省いたとき、ポートの並び順だけが違っても同じ中身になる(最初のポートにしない)ことを確かめる。 |  |
| `TestHealthCheck_Record` | DB の形と行き来しても同じ中身で、省かれたものは NULL(nil)になることを確かめる。 |  |
| `TestNewInstance_State` | Pod の事実から Instance の state を決める規則を確かめる。 |  |
| `TestNewInstance_LastError` | last_error が、失敗とみなす待ちの理由と、一番新しい終了から作られ、 正常な待ち(ContainerCreating など)と自由文を含まないことを確かめる。 |  |
| `TestLogQuery_New` | 絞り込みの検証と、読む向きの決まりを確かめる。 |  |
| `TestLogQuery_RoundsUpTime` | DB より細かい時刻を切り上げることを確かめる。 |  |
| `TestLogCursor_Decode` | cursor が元に戻り、DB に渡せない値を断ることを確かめる。 |  |
| `TestLogPage_New` | どちらの向きでも古い順に返し、続きの位置が読んだ最後の行を指すことを確かめる。 |  |
| `TestLogFollow_New` | 追尾で使えない指定と、Last-Event-ID の形を確かめる。 |  |
| `TestSpec_Mounts` | mounts の path と name の決まり、個数、files との重なりを確かめる。 |  |
| `TestMount_Check` | 無い Volume、専有の使用中、台数の決まりを確かめる。共有はどれも断らない。 |  |
| `TestSpec_APIPermissions` | api_permissions の決まりと、DB の形への行き来を確かめる。 |  |
| `TestSpec_SamePermissions` | 並び順の違いだけなら同じ中身とみなし、対象か操作が違えば違うとみなすことを確かめる。 |  |
| `TestPrincipal_Allows` | Workload の鍵でできることが、自分の Tenant の、書いた操作と対象だけなことを確かめる。 |  |
| `TestPrincipal_ReadableNames` | 一覧で読める name を確かめる。 |  |
| `TestPaaSKey_New` | (コメント無し。名前のとおり) |  |
| `TestPaaSKey_Matches` | (コメント無し。名前のとおり) |  |
| `TestPrincipal_NewPaaSPrincipal` | (コメント無し。名前のとおり) |  |
| `TestWorkload_Restart` | 再起動が restart_generation と generation を 1 ずつ増やし、版と台数は変えず、 削除中なら断ることを確かめる。 |  |
| `TestWorkload_SupersededVersions` | 反映が終わるまでは外れた版を覚え、終わった後の最初の変更で空にすることを確かめる。 |  |
| `TestRoute_Address` | host と path の決まりを確かめる。 |  |
| `TestRoute_InputProblems` | 誤りをまとめて返すことと、ID の読み方を確かめる。 |  |
| `TestRoute_Status` | 状態の決め方を確かめる。付け替えた後を見るまでは ready にしない。 |  |
| `TestRoute_Retarget` | 付け替えで世代が進むこと、同じ向け先なら何も変わらないこと、断る場合を確かめる。 |  |
| `TestRoute_RequestDelete` | もう一度の削除で、最初の時刻が残ることを確かめる。 |  |
| `TestRouteTarget_Accept` | 向けられる相手を確かめる。 |  |
| `TestSpec_SameContent` | 同じ中身か違う中身かの判断(dev-docs/testing.md の「Spec の比較」)を確かめる。 |  |
| `TestSpec_SameContentOmitted` | command と args を省いたものと、空の配列を送ったものが同じことを確かめる。 |  |
| `TestSpec_RestoreWithSecrets` | 暗号化して保存した Spec を復号して戻すと、元の中身と同じになることと、 復号できないときに値が出ないことを確かめる。 |  |
| `TestSpec_SameNonSecret` | 秘密の値を除いた比較が、秘密の値の中身だけを無視し、他の違いは見逃さないことを確かめる。 |  |
| `TestSpec_SameFilesAndPorts` | ファイルとポートの比べ方を、1つずつの違いで確かめる(env の比べ方の確認が、ここで抜けないように)。 |  |
| `TestSpec_EveryFieldIsCompared` | Spec の項目を足したのに、比較に入れ忘れることを防ぐ。 すべての項目を1つずつ変えて、比較に効くか(効かないと決めたものだけが同じ)を確かめ、項目の数が表と合うかも見る。 |  |
| `TestSpec_Ports` | ポートの決まりを確かめる。 |  |
| `TestName_New` | name の決まりを確かめる(Workload とポートで同じ)。 |  |
| `TestSpec_Env` | 環境変数の決まりを確かめる。 |  |
| `TestSpec_Files` | ファイルの path と中身の決まりを確かめる。 |  |
| `TestSpec_Record` | 秘密の値だけが暗号化され、平文が記録に入らないことを確かめる。 |  |
| `TestSpec_RecordSealFailure` | 暗号化に失敗したとき、秘密の値がエラーの文に入らないことを確かめる。 |  |
| `TestSpec_Restore` | DB の行から戻した Spec が、秘密の値を持たず、応答で値を返さないことを確かめる。 |  |
| `TestWorkloadRequest_NoLeak` | 秘密の値を非公開のフィールドに持つ型(入力、EnvVar、File、Spec、WorkloadRequest、Workload)を どの方法で出力しても、値が出ないことを確かめる。 |  |
| `TestWorkloadRequest_NoLeakInErrors` | 不正な入力のエラーの文に、秘密の値が入らないことを確かめる。 |  |
| `TestSpec_ValueRequired` | value と content が必須で、空文字は通ることを確かめる。 |  |
| `TestSpec_EnvEntryLimit` | 「名前=値」が 131071 バイトまでで、名前の長さも数えることを確かめる。 |  |
| `TestSpec_CommandItemLimit` | command と args を合わせて 1000 個までであることを確かめる。 |  |
| `TestSpec_RecordSlots` | 暗号化の置き場所に、Workload の ID、版、種類、名前が入ることを確かめる。 |  |
| `TestNewSpec_Defaults` | 省いた項目に既定値が入ることを確かめる。 |  |
| `TestNewSpec_DefaultsCappedByLimits` | 省いた項目の既定値が上限より大きいとき上限の値になり、 上限が既定値以上なら既定値のままであることを確かめる(MAX_* を下げた環境で、上限を超える値が通らないようにするため)。 |  |
| `TestNewSpec_Numbers` | 資源と秒数の境界の値を確かめる。 |  |
| `TestNewSpec_LimitsFromEnvironment` | 上限を変えると、通る値と断る値が変わることを確かめる。 |  |
| `TestNewSpec_Image` | イメージの決まりを確かめる。 |  |
| `TestNewSpec_Command` | command と args の NUL と大きさの決まりを確かめる。 |  |
| `TestNewSpec_Size` | env と files の合計の境界(ちょうど 1MiB は通る)と、バイト数で数えることを確かめる。 |  |
| `TestNewSpec_MultipleProblems` | 複数の誤りを、項目の場所つきで一度に返すことを確かめる。 |  |
| `TestNewSpec_Unsupported` | まだ使えない項目を、受け取った上で断ることを確かめる。 |  |
| `TestSpec_Publish` | 版と digest と時刻(DB の精度)が決まることを確かめる。 |  |
| `TestNewSpec_ManyItems` | 個数の上限を確かめる(ports 50、env 1000、files 100)。 |  |
| `TestSpecVersion_New` | 指された版の番号の確かめ方(省略、1 未満、int32 を超える値)を確かめる。 |  |
| `TestTenantName_New` | name の長さと空白の扱いを確かめる。 |  |
| `TestQuotaInput_Overlay` | 省いた項目が土台の値のままになることと、範囲の確認を確かめる。 |  |
| `TestTenantID_New` | ID が UUID v7 で、続けて作ると必ず昇順になることと、namespace が t- + ID になることを確かめる。 UUID の作り手は、同じプロセスの中で順序を保証するので、時間を空けずに確かめられる。 |  |
| `TestTenant_Status` | 削除の受け付けと status から、API の状態が決まることを確かめる。 |  |
| `TestTenant_New` | 作った Tenant の中身を確かめる。 |  |
| `TestTenant_Apply` | 変更の適用を確かめる。 |  |
| `TestTenant_RequestDelete` | 削除の受け付けが2回目で変わらないことを確かめる。 |  |
| `TestTenantCursor_Decode` | cursor が元に戻ることと、壊れた文字列を断ることを確かめる。 |  |
| `TestTenantCursor_Range` | 時刻が範囲の外(負、西暦 10000 年以降)の cursor を断ることを確かめる。 範囲の外の時刻を DB に渡すと問い合わせが失敗して 500 になるので、400 にする。 |  |
| `TestTenant_CheckAcceptsWorkloads` | 削除中の Tenant だけが Workload の作成を受け付けないことを確かめる。 |  |
| `TestSpec_Job` | job の項目の既定値、範囲の端、使えない項目を確かめる。 |  |
| `TestWorkload_Job` | job の最初の状態と、long_running だけの操作を断ることを確かめる。 |  |
| `TestWorkloadRequest_New` | name、type、count の決まりと、複数の誤りを一度に返すことを確かめる。 |  |
| `TestCount_New` | 台数の境界を確かめる。 |  |
| `TestWorkload_Status` | 状態の導出(dev-docs/database.md の「状態と削除の列の分け方」)を確かめる。 |  |
| `TestWorkload_Reasons` | 変えた後を watcher がまだ見ていない間は、古い理由を返さないことを確かめる。 |  |
| `TestWorkload_InternalAddress` | ポートがあるときだけ、クラスタ内のアドレスが組み立てられることを確かめる。 |  |
| `TestWorkload_New` | 作った Workload が、watcher の列を持たず、版 1 から始まることを確かめる。 |  |
| `TestWorkload_Scale` | 台数の変更と、削除中の拒否と、generation の増え方を確かめる。 |  |
| `TestWorkload_ScaleThenStatus` | 台数を変えた直後に、古い running が返らないことを確かめる(変更から状態までの一続き)。 |  |
| `TestWorkload_RequestDelete` | 削除の受け付けが、2回目でも最初の時刻のままであることを確かめる。 |  |
| `TestWorkloadCursor_Encode` | cursor の往復と、壊れた cursor を断ることを確かめる。 |  |
| `TestWorkloadID_Parse` | UUID の形でない ID が「無い」扱いになることを確かめる。 |  |
| `TestTenant_AdmitWorkload` | Workload の数の上限と、削除中の Tenant への拒否を確かめる。 |  |

## runner/src/registry(17 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestGuard_Check` | 公開のアドレスだけを許し、内部のアドレスと、IPv4 を別の形で書いたものを断ることを確かめる。 |  |
| `TestGuard_Allowed` | 環境変数で足した範囲だけが、内部のアドレスでも通ることを確かめる。 |  |
| `TestGuard_NoProxy` | 環境変数のプロキシを使わない通信路であることを確かめる(プロキシ経由だと、接続先の確認が効かない)。 |  |
| `TestClient_ResolveBlocked` | 許していない宛先には、通信が届く前に断ることを確かめる(直接の IP、localhost)。 |  |
| `TestClient_ResolveRedirectBlocked` | 許した宛先から、許していない宛先へリダイレクトされても、断ることを確かめる。 |  |
| `TestClient_ResolveTokenRealmBlocked` | 認証の取得先(realm)が許していない宛先でも、断ることを確かめる。 |  |
| `TestClient_ResolveAllowedRange` | 許した範囲の宛先なら通り、範囲の外は断ることを確かめる。 |  |
| `TestClient_ResolveErrorText` | レジストリの応答の本文が、エラーの文に入らないことを確かめる(HTTP の番号と種類だけ)。 |  |
| `TestClient_Resolve` | タグから digest を取り出し、index の digest になることを確かめる。 |  |
| `TestClient_ResolveDigest` | digest で指定されたときは、問い合わせずにそのまま使うことを確かめる(タグとの併記でも digest を使う)。 |  |
| `TestClient_ResolveErrors` | レジストリの失敗を、API で区別するエラーにすることを確かめる。 |  |
| `TestClient_ResolveTimeout` | 時間切れと接続の失敗が「問い合わせられない」になることを確かめる。 |  |
| `TestClient_ResolveToken` | 認証のトークンを要求するレジストリ(Docker Hub の形)で、トークンを取ってから問い合わせることを確かめる。 |  |
| `TestClient_ResolveInvalid` | イメージの書き方が不正なとき、ErrInvalidImage になり、通信しないことを確かめる。 digest 付きの書き方も含めて、崩れた名前(foo//bar、-foo など)を断る。 |  |
| `TestClient_ResolveValidNames` | 正しい書き方(digest 付きも含む)が断られないことを確かめる(上の断る側が厳しすぎないことの確認)。 |  |
| `TestClient_Pinned` | docker.io の省略形が補われ、レジストリの名前から書く形になることを確かめる。 |  |
| `TestClassify_Cancel` | 呼び出し側の取り消しも「問い合わせられない」になる(イメージが無いとは言わない)ことを確かめる。 |  |

## runner/src/repository(66 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIKeyRepository_Find` | 使える鍵の権限と Tenant を返し、使えない状態では ErrUnauthorized になることを確かめる。 | 使う |
| `TestAPIKeyRepository_Target` | 対象の Tenant と name を返し、無ければ ErrWorkloadNotFound になることを確かめる。 | 使う |
| `TestAPIKeyRepository_ActiveUnique` | 使える鍵が版ごとに1つしか作れず、使えなくした後は作れることを確かめる。 | 使う |
| `TestWorkloadRepository_ListNames` | 一覧を name で絞り、cursor と組み合わせても、続きが正しいことを確かめる。 | 使う |
| `TestHistoryRepository_List` | ほかの Workload の行を混ぜず、同じ時刻の行があっても、抜けも重複も無く新しい順にたどれることを確かめる。 | 使う |
| `TestLogTailRepository_ReadAfterInCommitOrder` | id の順とコミットの順が逆でも、抜けも重複も無いことを確かめる。 | 使う |
| `TestLogTailRepository_ReadAfter` | 絞り込み、行の有無、上限、Workload の有無を確かめる。 | 使う |
| `TestLogTailRepository_ReadAfterBySize` | 大きい行を大きさの上限で区切ることを確かめる(1行は必ず返す)。 | 使う |
| `TestLogRepository_List` | 絞り込みと、両方の向きのページを確かめる。 | 使う |
| `TestLogRepository_ListBySize` | message の合計の上限で切り、続きから全部読めることを確かめる。 | 使う |
| `TestRouteRepository_HostConcurrent` | 複数の Tenant が同時に同じ host を作っても、1つの Tenant だけが使えることを確かめる。 | 使う |
| `TestRouteRepository_TargetDeletedConcurrently` | 向け先の削除と同時に作っても、宙に浮いた Route が残らないことを確かめる。 | 使う |
| `TestRouteRepository_Constraint` | アプリの確認を通らなくても、DB の制約が host の取り合いを断ることを確かめる。 | 使う |
| `TestRouteRepository_Operations` | 保存、一覧の絞り込み、host と path の重なり、付け替えを確かめる。 | 使う |
| `TestRouteRepository_ProtectsTarget` | Route が向いている Workload の削除と、ポートを無くすデプロイと巻き戻しを断ることを確かめる。 | 使う |
| `TestRouteRepository_TenantDeleting` | 削除中の Tenant には作れず、Tenant の行を消すと Route も一緒に消えることを確かめる。 | 使う |
| `TestRouteRepository_SameTimestamp` | 変更の時刻が前の書き込みと同じでも、削除の受け付けが保存されることを確かめる。 | 使う |
| `TestTenantRepository_Create` | 保存と読み出しを確かめる。 | 使う |
| `TestTenantRepository_Update` | 変更が runner の列だけを書き、watcher の列に触れないことを確かめる。 | 使う |
| `TestTenantRepository_UpdateRollback` | 変更が失敗したら何も保存されないことと、無い行の扱いを確かめる。 | 使う |
| `TestTenantRepository_Delete` | 削除の受け付けが最初の時刻のまま残ることを確かめる。 | 使う |
| `TestTenantRepository_List` | 作った順に並び、cursor で重複も抜けもなく最後まで読めることを確かめる。 | 使う |
| `TestTenantRepository_ConcurrentUpdate` | 同時の変更が行ロックで順番に処理され、片方の更新が消えないことを確かめる。 1 つ目がロックを持ったまま止まり、2 つ目がロックを待つのを確かめてから、1 つ目を進める。 | 使う |
| `TestWorkloadRepository_WriteColumns` | 保存で書く列が、workloadRow の列のうち、作るときに決まって変わらないもの(id など)を除いたすべてであることを確かめる。 列を足したのに、書く列に足し忘れる(restart_generation のように、変えても保存されない)ことを防ぐ。 |  |
| `TestWorkloadRepository_ChooseSpecVersions` | Spec の一覧の切り方(件数、中身の大きさ、最低 1 件)を確かめる。 |  |
| `TestWorkloadRepository_NoWatcherWrites` | 実際の Create と Update が発行した SQL が、watcher の列を書かないことを確かめる。 SQL の部品を組み立てて調べるのではなく、本物の repository を動かして、発行された SQL を見る。 | 使う |
| `TestWorkloadRepository_Generation` | generation が 1 から始まり、台数の変更で進み、同じ台数では進まず、 watcher の observed_generation を上書きしないことと、状態の導出が DB を通しても同じになることを確かめる。 | 使う |
| `TestWorkloadRepository_DuplicateID` | ID の重複(主キーの違反)が、name の重複(ErrNameTaken)と区別されることを確かめる。 | 使う |
| `TestWorkloadRepository_SpecRoundTrip` | Spec のすべての項目を、他と区別できる値で保存し、読み戻せることを確かめる。 秘密の値は、保存された暗号文を、置き場所つきで復号して、元の値に戻ることまで確かめる。 | 使う |
| `TestWorkloadRepository_InternalAddress` | ポートがある Workload にだけ、クラスタ内のアドレスが付くことを確かめる。 | 使う |
| `TestWorkloadRepository_DeployConcurrentDifferent` | 同時の2つのデプロイ(違う中身)が順番に処理され、 版が重複せず(2 と 3)、後の方が今の版になり、どちらの Spec も残ることを確かめる。 | 使う |
| `TestWorkloadRepository_DeployConcurrentSame` | 同時の2つのデプロイで、2つ目が、1つ目が書いた版を今の版として読むことを確かめる。 同じ中身なら、2つ目は新しい版を作らない(版が増えない)。ロックを取る前に読んでいると、古い版を読んで、同じ中身が2回できる。 | 使う |
| `TestWorkloadRepository_DeployAndScale` | デプロイ(ポートを無くす)の途中に来た台数の変更が待ち、 どちらの変更も残ること、台数の変更の応答の internal_address が、デプロイ後の版(ポートなし)のものになることを確かめる。 ロックと読み込みを1つの文にすると、ロックを待った後も、デプロイ前の版のポートの有無を読んでしまう。 | 使う |
| `TestWorkloadRepository_DeployAndDelete` | デプロイの途中に来た削除が待ち、削除の印も新しい版も残ることを確かめる。 | 使う |
| `TestWorkloadRepository_DeployAfterDelete` | 削除が先に確定していたら、待っていたデプロイが ErrWorkloadDeleting で断られ、版が増えないことを確かめる。 | 使う |
| `TestWorkloadRepository_Deploy` | 新しい版の挿入と版の切り替えが1つのトランザクションで行われ、 一番大きい版 + 1 になり、応答のポートの有無(internal_address)が新しい版のものになることを確かめる。 | 使う |
| `TestWorkloadRepository_DeployNoWrite` | plan が nil(同じ中身)を返したとき、行も xmin も変わらないことと、 今の版への巻き戻しと、同じ台数への変更でも書かないことを確かめる。 | 使う |
| `TestWorkloadRepository_DeployRefusals` | plan のエラー(削除中など)では何も保存されないことと、 Workload が無いことを確かめる。 | 使う |
| `TestWorkloadRepository_RollbackTarget` | 巻き戻しが、指定した版の行(無ければ nil)を渡し、版が無ければ何も書かないことを確かめる。 | 使う |
| `TestWorkloadRepository_Job` | job の保存と読み出し、終わった job を数の上限に数えないことを確かめる。 | 使う |
| `TestWorkloadRepository_ScaleAndDeleteSerialized` | 台数の変更の途中(Workload の行をロックしている間)に来た削除が、 変更が終わるまで待ち、削除も台数の変更も失われないことを確かめる。 ロックが無いと、削除が古い行を読んで書き、台数の変更か削除の印のどちらかが消える。 | 使う |
| `TestWorkloadRepository_ScaleWaitsForTenantDelete` | Tenant の削除の受け付けの途中(Tenant を FOR UPDATE でロックしている間)に 来た台数の変更が待ち、削除が確定した後に ErrTenantDeleting で断られることを確かめる。 Tenant をロックしなければ、削除前の状態を読んで、削除中の Tenant の中を変えてしまう。 | 使う |
| `TestWorkloadRepository_CreateWaitsForTenantLock` | Tenant が FOR SHARE でロックされている間(Workload の変更の途中など)、 Workload の作成が待つことを確かめる。作成が Tenant を FOR UPDATE でロックするので、数の確認と書き込みの間に、他の変更が入らない。 | 使う |
| `TestWorkloadRepository_ConcurrentScales` | 同じ Workload への同時の台数の変更が、順番に処理され、 generation が変更の回数だけ増えることを確かめる(読んでから書くまでに、他の変更が入らない)。 | 使う |
| `TestWorkloadRepository_RestartDuringDeploy` | デプロイの途中に来た再起動がロックを待ち、 デプロイの版と再起動の回数の両方が残り、generation が 2 増える(どの変更も消えない)ことを確かめる。 | 使う |
| `TestWorkloadRepository_RestartKeepsWatcherColumns` | 再起動が runner の列だけを書き、watcher の列(status など)を変えないことを確かめる。 | 使う |
| `TestSpecRow_HealthCheckNull` | ヘルスチェックを省いた Spec が NULL で保存され、読み戻しても省いたままであることを確かめる。 | 使う |
| `TestWorkloadRepository_RollbackDuringDeploy` | デプロイの途中に来た巻き戻しがロックを待ち、デプロイの後の状態を読んで、 版 3 を作ったうえで版 1 に戻ることを確かめる(ロックを外すと、古い状態を読んで版が混ざる)。 | 使う |
| `TestWorkloadRepository_ScaleDuringRollback` | 巻き戻しの途中に来た台数の変更が待ち、どちらも残ることを確かめる。 | 使う |
| `TestWorkloadRepository_DeleteDuringRollback` | 巻き戻しの途中に来た削除が待ち、削除の印と戻した版が残ることを確かめる。 | 使う |
| `TestWorkloadRepository_RollbackAfterDelete` | 削除が先に確定していたら、待っていた巻き戻しが断られ、版が動かないことを確かめる。 | 使う |
| `TestWorkloadRepository_RollbackRefusals` | 削除中の Workload と、削除中の Tenant の中の Workload への巻き戻しが、 版が動かないまま断られることを確かめる。 | 使う |
| `TestWorkloadRepository_ListSpecsBySize` | 中身の大きさの合計で一覧を切り、続きの印を返し、最低 1 件は返すことを確かめる。 | 使う |
| `TestWorkloadRepository_CurrentSpecRowMissing` | 今の版の Spec の行が無い不整合を、版が無い(404)ではなく内部のエラーにすることを確かめる。 | 使う |
| `TestWorkloadRepository_Create` | 保存と読み出し(Spec v1 を同じトランザクションで作る)と、 秘密の値が平文で入らないことを確かめる。 | 使う |
| `TestWorkloadRepository_NameUnique` | name が Tenant の中で一意(削除中も)で、別の Tenant なら同じ name でよいことを確かめる。 | 使う |
| `TestWorkloadRepository_CreateTenantStates` | Tenant が無いか削除中なら作れないことを確かめる。 | 使う |
| `TestWorkloadRepository_QuotaConcurrent` | 上限ぎりぎりで同時に作っても、上限を超えないことを確かめる。 数えるのと書くのが別のトランザクションだと、全部が通ってしまう。 | 使う |
| `TestWorkloadRepository_QuotaCountsDeleting` | 削除中の Workload も数に入ることと、上限 0 では作れないことを確かめる。 | 使う |
| `TestWorkloadRepository_SpecVersionForeignKey` | 存在しない版を指す Workload が、コミットで断られることを確かめる。 | 使う |
| `TestWorkloadRepository_TenantCascade` | Tenant の行を消すと、中の Workload と Spec も消えることを確かめる。 | 使う |
| `TestWorkloadRepository_UpdateKeepsWatcherColumns` | runner の更新が、watcher の列を上書きしないことを確かめる。 | 使う |
| `TestWorkloadRepository_UpdateStates` | 削除中の Tenant の中の変更が断られることと、Workload の削除は受け付けることを確かめる。 | 使う |
| `TestWorkloadRepository_List` | Tenant の中の Workload が作った順に並び、cursor で重複も抜けもなく読めることと、 別の Tenant のものが入らないこと、Tenant が無ければ ErrTenantNotFound を確かめる。 | 使う |
| `TestWorkloadRepository_TenantDeletingStatus` | Tenant が削除中なら、中の Workload の状態が deleting になることを確かめる。 | 使う |
| `TestWorkloadRepository_Specs` | Spec の取得と、版の新しい順の一覧と、無い版と無い Workload のエラーを確かめる。 | 使う |

## runner/src/service(45 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAuthService_AuthenticateWorkloadKey` | Workload の鍵の、通る場合と断る場合を確かめる。 |  |
| `TestAuthService_Authorize` | 対象の Workload が無いときと別の Tenant のときを、権限が無いのと同じに断ることを確かめる。 |  |
| `TestAuthService_Authenticate` | (コメント無し。名前のとおり) |  |
| `TestWorkloadService_DeployNewVersion` | 中身が違えば新しい版ができ、その版の置き場所で暗号化されることを確かめる。 |  |
| `TestWorkloadService_DeploySameContent` | 同じ中身(並び順とタグの書き方だけが違うものを含む)では何も書かず、暗号化もしないことを確かめる。 |  |
| `TestWorkloadService_DeployDifferentSecret` | 秘密の値が違うか、secret の印だけが違えば、新しい版ができることを確かめる。 |  |
| `TestWorkloadService_DeployUndecryptable` | 今の版の秘密の値を復号できないとき、違う中身とみなして新しい版を作り、 警告に値も鍵も暗号文も出さないことを確かめる。 |  |
| `TestWorkloadService_DeployDifferentSkipsDecrypt` | 秘密でない項目がもう違うなら、秘密の値を復号しない(鍵を失っていても、 警告なしに新しい版ができる)ことと、同じ形のときだけ復号することを確かめる。 |  |
| `TestWorkloadService_DeployDeletedMeanwhile` | レジストリに問い合わせている間に削除が確定したら、同じ中身でも、 何も変わらないと答えず、削除中として断ることを確かめる(保存の中で、もう一度確かめる)。 |  |
| `TestWorkloadService_DeployVersionNumber` | 巻き戻した後のデプロイが、一番大きい版 + 1 になることを確かめる。 |  |
| `TestWorkloadService_DeployRefusals` | Workload が無い、削除中、入力の不正、イメージの不正では、 保存せず、無い、削除中なら、レジストリに問い合わせる前に断ることを確かめる。 |  |
| `TestWorkloadService_DeployInvalid` | 入力の不正とイメージの不正の項目の場所に spec. が付かないこと、 イメージが無いときに書かないことを確かめる。 |  |
| `TestWorkloadService_Rollback` | 巻き戻しの決まりを確かめる。 |  |
| `TestHistoryService_List` | 続きの位置が最後に返した行になり、Workload が無いときと読めないときに失敗することを確かめる。 |  |
| `TestInstanceService_List` | Workload の Tenant と ID で Instance を読み、無い Workload には Kubernetes を呼ばないことを確かめる。 |  |
| `TestInstanceService_ListTimeout` | Kubernetes が応答しないとき、決めた時間で問い合わせを打ち切ることを確かめる。 |  |
| `TestKeyLimiter_Allow` | 一度に呼べる回数、時間での回復、鍵ごとに別に数えることを確かめる。 |  |
| `TestKeyLimiter_Follow` | 同時の追尾が鍵ごとに 5 本までで、終われば空くことを確かめる。 |  |
| `TestKeyLimiter_Sweep` | 使われなくなった鍵の分を捨てることを確かめる。 |  |
| `TestLogFollowService_Follow` | 始まりの位置、位置の進め方、Workload が消えた後の閉じ方を確かめる。 |  |
| `TestLogFollowService_FollowErrors` | 始める前の失敗、上限、途中の失敗、停止を確かめる。 |  |
| `TestLogService_ListByWorkload` | Workload の Tenant と ID で絞り、別の Workload を指定できないことを確かめる。 |  |
| `TestLogService_ListByTenant` | Tenant で絞り、無い Tenant と失敗をエラーにすることを確かめる。 |  |
| `TestWorkloadService_Restart` | 再起動が restart_generation を増やし、版を変えず、無い Workload と削除中を断ることを確かめる。 |  |
| `TestRouteService_Operations` | 作成、取得、一覧の区切り、付け替え、削除を確かめる。 |  |
| `TestRouteService_Errors` | 入力の誤りと、保存の失敗がそのまま返ることを確かめる。 |  |
| `TestWorkloadService_Specs` | Spec の取得と一覧(版の新しい順)を確かめる。 |  |
| `TestWorkloadService_ListSpecsCutBySize` | 中身の大きさの上限を repository に渡し、大きさで切ったときも続きの cursor を返すことを確かめる。 |  |
| `TestTenantService_Create` | 作成の手順を確かめる。 |  |
| `TestTenantService_Get` | 取得を確かめる。 |  |
| `TestTenantService_Update` | 変更を確かめる。 |  |
| `TestTenantService_Delete` | 削除の受け付けを確かめる。 |  |
| `TestTenantService_List` | ページ分けを確かめる。 |  |
| `TestTenantService_ListEdges` | 件数がちょうど limit のときと、不正な cursor、保存の失敗を確かめる。 |  |
| `TestWorkloadService_Create` | digest に固定してから保存し、秘密の値だけが暗号化されることを確かめる。 |  |
| `TestWorkloadService_CreateCountZero` | count 0 で作ると stopped から始まることを確かめる。 |  |
| `TestWorkloadService_CreateRejects` | 断る場合に、レジストリにも DB にも触れないことを確かめる。 |  |
| `TestWorkloadService_CreateStoreErrors` | 保存の失敗(同じ name、上限)がそのまま伝わることを確かめる。 |  |
| `TestWorkloadService_CreateSealFailure` | 暗号化の失敗でエラーの文に秘密の値が入らないことを確かめる。 |  |
| `TestWorkloadService_Scale` | 台数の変更と、削除中の拒否、範囲外の拒否を確かめる。 |  |
| `TestWorkloadService_Delete` | 削除の受け付けが、2回目でも最初の時刻のままであることを確かめる。 |  |
| `TestWorkloadService_List` | 1件多く読んで続きを知ることと、cursor の扱いを確かめる。 |  |
| `TestWorkloadService_ListRejects` | 一覧の limit が 0 以下、壊れた cursor、無い Tenant を断ることを確かめる。 |  |
| `TestWorkloadService_ListSpecsRejects` | Spec の一覧の limit が 0 以下と、壊れた cursor を断ることを確かめる。 |  |
| `TestWorkloadService_Get` | 取得と、無い Workload のエラーを確かめる。 |  |

## runner/src/volume/controller(1 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestVolumeController_API` | 各 API の番号と応答の形、エラーの code を確かめる。 |  |

## runner/src/volume/model(4 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestVolume_New` | name と容量の端を確かめる。 |  |
| `TestVolume_Status` | watcher の列と削除の受け付けから状態を決めることを確かめる。 |  |
| `TestVolume_Resize` | 増やすだけであること、上限、途中の変更、削除中を確かめる。 |  |
| `TestVolumeCursor_Decode` | cursor が元に戻ることと、壊れた cursor を断ることを確かめる。 |  |

## runner/src/volume/repository(2 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestVolumeRepository_Operations` | 保存、一覧、容量の変更、削除の受け付け、name の一意を確かめる。 | 使う |
| `TestVolumeRepository_QuotaConcurrent` | 同時に作っても、合計の上限を超えないことを確かめる。 | 使う |

## runner/src/volume/service(2 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestVolumeService_Operations` | 作成、取得、一覧の区切り、容量の変更、削除を確かめる。 |  |
| `TestVolumeService_Errors` | 入力の誤りと、保存の失敗がそのまま返ることを確かめる。 |  |

## shared/database(12 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestDatabase_VerifyCluster` | (コメント無し。名前のとおり) | 使う |
| `TestDatabase_AddSessionParameters` | (コメント無し。名前のとおり) |  |
| `TestInstrument_Spans` | DB への問い合わせが親の区間の中の区間になり、SQL の値が属性に入らないことを確かめる。 | 使う |
| `TestInstrument_PoolMetrics` | 接続の数と待ちのメトリクスが出ることを確かめる。 | 使う |
| `TestLeader_ObserveConnectionLoss` | 接続が切れて止まれば gauge が 0 になり、もう一度リーダーになれば 1 に戻ることを確かめる。 | 使う |
| `TestLeader_Observe` | リーダーの間だけ gauge が 1 になり、止まれば 0 に戻ることを確かめる。 | 使う |
| `TestLeader_RunOnce` | 1回だけ動くこと、結果を返すこと、別の台がリーダーなら動かさずに失敗することを確かめる。 | 使う |
| `TestLeader_OnlyOneAtATime` | (コメント無し。名前のとおり) | 使う |
| `TestLeader_TakesOverWhenConnectionIsLost` | (コメント無し。名前のとおり) | 使う |
| `TestLeader_NamesAreIndependent` | (コメント無し。名前のとおり) | 使う |
| `TestLeader_ReturnsWorkError` | (コメント無し。名前のとおり) | 使う |
| `TestOpen_MaxOpenConns` | WithMaxOpenConns で、接続の数の上限が決まることを確かめる。 | 使う |

## shared/health(2 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestCheckHTTP_Status` | (コメント無し。名前のとおり) |  |
| `TestCheckHTTP_Unreachable` | (コメント無し。名前のとおり) |  |

## shared/httpauth(1 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestHTTPAuth_BearerToken` | (コメント無し。名前のとおり) |  |

## shared/httpobserve(8 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestObserver_Wrap` | (コメント無し。名前のとおり) |  |
| `TestObserver_TraceparentAndSecrets` | traceparent の引き継ぎと、秘密の値が記録に入らないことを確かめる。 |  |
| `TestObserver_Metrics` | (コメント無し。名前のとおり) |  |
| `TestObserver_Labels` | (コメント無し。名前のとおり) |  |
| `TestObserver_Panic` | (コメント無し。名前のとおり) |  |
| `TestObserver_Status` | (コメント無し。名前のとおり) |  |
| `TestObserver_Log` | (コメント無し。名前のとおり) |  |
| `TestObserver_LongLived` | 長くつなぎ続ける呼び出しを、区間と応答時間に入れず、数には入れることを確かめる。 |  |

## shared/kube(9 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestCache_Get` | 写しにあれば API を読まないこと、無ければ API に聞くこと、印の無い context では必ず API を読むことを確かめる。 |  |
| `TestCache_List` | ラベル、項目、件数で絞ることと、写しで答えられない条件では API を読むことを確かめる。 |  |
| `TestCache_NotStarted` | 写しを作る前は、API を読むことを確かめる。 |  |
| `TestCache_RefusesWrites` | 写しを読んだ判断のままでは、どの書き込みも API サーバーに届かず、やり直しで届くことを確かめる。 |  |
| `TestClient_NotifyChanges` | 今あるもの、変わったもの、消えたものが、Kubernetes の種類ではなく実行基盤の種類と ID で届くことを確かめる。 |  |
| `TestClient_NotifyChangesLabels` | ラベルから一番細かい種類を選び、ID の読めないものを捨てることを確かめる。 |  |
| `TestClient_Tracing` | Kubernetes への呼び出しが区間になり、認証の値が入らないことを確かめる。 |  |
| `TestClient_HandlePods` | Pod の変化(今あるもの、変わったもの、消えたもの)が、順に渡ることを確かめる。 |  |
| `TestClient_TuneRateLimit` | 呼び出し回数の制限が client-go の既定(5 QPS、バースト 10)より上がることを確かめる。 |  |

## shared/model(11 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestCluster_New` | (コメント無し。名前のとおり) |  |
| `TestCluster_Verify` | (コメント無し。名前のとおり) |  |
| `TestFreshness_CachedFirst` | 書く必要があるときだけ、API を読んで動かし直すことを確かめる。 |  |
| `TestProbeRecord_EffectiveReadiness` | readiness を省いたとき、番号が一番小さい http か tcp のポートへの TCP 接続になり、 並び順に左右されず、udp だけ、ポート無しでは確かめないことを確かめる。 |  |
| `TestReasonCode_Order` | 理由の並び順に、すべての code が1回ずつ入っていることを確かめる。 |  |
| `TestSharedKey_New` | (コメント無し。名前のとおり) |  |
| `TestSharedKey_Matches` | (コメント無し。名前のとおり) |  |
| `TestProtocol_Transport` | http と tcp は TCP、udp は UDP になることを確かめる。 |  |
| `TestTenantID_Namespace` | namespace が t- + ID になることを確かめる。 |  |
| `TestWorkloadID_String` | ID の文字列がそのまま返ることを確かめる。 |  |
| `TestWorkloadID_OwnedBy` | managed-by と workload-id の両方が合うときだけ自分のものと判定することを確かめる。 |  |

## shared/secret(11 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestCipher_APIToken` | 同じ ID なら同じ鍵、ID か暗号化の鍵が違えば違う鍵になり、出力に鍵が出ないことを確かめる。 |  |
| `TestCipher_ParseAPIToken` | 形の違う文字列を断ることを確かめる。 |  |
| `TestCipher_SealOpen` | 暗号化と復号の往復と、同じ値でも暗号文が毎回違うことを確かめる。 |  |
| `TestCipher_OpenFailure` | 改ざん、短すぎる暗号文、知らない鍵、壊れた base64 で失敗し、panic しないことを確かめる。 |  |
| `TestCipher_SlotBinding` | 暗号文を別の置き場所に写すと復号に失敗することを確かめる。 |  |
| `TestNewCipher_InvalidKey` | 鍵の長さの誤りを断り、エラーの文に鍵の値が出ないことを確かめる。 |  |
| `TestCipher_KeyID` | 鍵の ID が、鍵の SHA-256 の先頭 8 バイトの 16 進数に固定されていることを確かめる。 期待値は、0x01 を 32 個並べた鍵の SHA-256 を、別に計算したもの。ID の決め方が変わると、DB の暗号文が読めなくなる。 |  |
| `TestCipher_SealRandomFailure` | 乱数が取れなければ暗号化が失敗することを確かめる(固定の nonce で暗号化しない)。 |  |
| `TestValue_NeverLeaks` | どの出力の方法でも、値が出ないことを確かめる(非公開のフィールドに持つ構造体も含む)。 |  |
| `TestValue_ZeroValue` | ゼロ値の Reveal が空で、出力にも値が出ないことを確かめる。 |  |
| `TestValue_UnmarshalJSON` | JSON の文字列から読めることと、文字列でないものを型の違いとして断ることを確かめる。 要求の本文をこの型で受ければ、丸ごとログに出しても値が漏れない。 |  |

## shared/service(7 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestLoop_Instrument` | 仕事1回ごとに区間ができ、失敗したら区間にエラーが付くことを確かめる。 |  |
| `TestLoop_RunStopsWhenClusterDiffers` | DB のクラスタと違うときに、仕事をせずにエラーを返すことを確かめる。 |  |
| `TestLoop_RunStopsWhenClusterIDIsUnavailable` | クラスタの ID が取れないときに、仕事をせずにエラーを返すことを確かめる。 |  |
| `TestLoop_RunRepeatsStepsAndContinuesAfterFailure` | 仕事を間隔ごとに繰り返し、1つが失敗しても残りを続け、止めたら nil で戻ることを確かめる。 |  |
| `TestLoop_RunSkipsClusterCheckWithoutIdentifier` | クラスタの確認が無い(nil)なら、確認せずに仕事を1回以上することを確かめる。 |  |
| `TestQueue_Take` | 届いた順に渡し、待っている間の同じものを1つにまとめ、取り出した後のものはもう一度積むことを確かめる。 |  |
| `TestLoop_Watch` | 始めに全部を見直し、その後は変わった1つだけを間隔を待たずに見直し、 見直している間の変化を落とさず、途中で止めて始め直しても、また全部の見直しから始まることを確かめる。 |  |

## shared/telemetry(7 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestLoadConfig_Endpoint` | (コメント無し。名前のとおり) |  |
| `TestTelemetry_Setup` | (コメント無し。名前のとおり) |  |
| `TestTelemetry_ServiceName` | サービス名の決め方(環境変数が先、無ければ渡された名前)を確かめる。 |  |
| `TestTelemetry_Unreachable` | 送り先が落ちていても起動できることを確かめる。 |  |
| `TestTelemetry_InstanceID` | プロセスごとに違う instance ID が付くことを確かめる。 複数台のリーダーの gauge が同じ系列に重ならないようにするため。 |  |
| `TestTelemetry_Logger` | (コメント無し。名前のとおり) |  |
| `TestTelemetry_Shutdown` | (コメント無し。名前のとおり) |  |

## tools/checks(19 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestCodeIndex_Write` | 型、関数、メソッドが、コメントの最初の文つきで載り、テストのファイルは載らないことを確かめる。 |  |
| `TestWriteDocument_Updated` | 更新日時が、中身が変わったときだけ変わることを確かめる。 |  |
| `TestReadColumnWriters_Parse` | 複数の列を持つ行と複数のサービスを読み、「書く」の無い表は読まないことを確かめる。 |  |
| `TestCheckColumnWriters_Fields` | 書いてよい列だけを持つ構造体は通り、他のサービスの列と無い列は指摘することを確かめる。 |  |
| `TestCheckColumnWriters_Feature` | 機能ごとに分けた repository(src/volume/repository など)も見ることを確かめる。 |  |
| `TestCheckCoverage_Minimum` | model と service だけを数え、下限を下回るものとテストの無いものを指摘することを確かめる。 |  |
| `TestCheckDockerfiles_Rules` | digest、Go の版、ステージ、ヘルスチェック、同じ形を確かめる。 |  |
| `TestCheckDocReferences_Paths` | 実在する経路とサービスの中の相対の経路は通し、無い経路と、ひな形は扱いを分けることを確かめる。 |  |
| `TestCheckAlwaysReadSize_Limit` | 読み込む文書も合わせて数え、上限を超えたときだけ指摘することを確かめる。 |  |
| `TestCheckFeatureImports_Boundaries` | 機能の中と base への import だけを通し、ほかの機能と、外からの import を止めることを確かめる。 |  |
| `TestCheckShortNames_Declarations` | 1文字の名前を宣言のどの場所でも見つけ、長い名前と `_` は指摘しないことを確かめる。 |  |
| `TestRun_Layout` | 決まりどおりのリポジトリは通り、internal/ とサービスのファイルの不足は指摘することを確かめる。 |  |
| `TestReadServices_Parse` | コメントと空行を除いて、サービスの一覧を読むことを確かめる。 |  |
| `TestCheckRegistrations_Missing` | 足されている場所は通り、足し忘れた場所は指摘することを確かめる。 |  |
| `TestCheckSource_Comments` | 型と関数(非公開、メソッドも)のコメントの有無と、名前で始まっているかを確かめる。 |  |
| `TestCheckSource_PackageComment` | パッケージのコメントが、どれか1つのファイルにあればよいことを確かめる。 |  |
| `TestCheckSource_FileLength` | ファイルの行数の上限(テスト以外 300 行、テスト 500 行)を確かめる。 |  |
| `TestCheckSource_LayerFunctions` | 層のパッケージの公開関数が New... だけであることを確かめる。 |  |
| `TestCheckSource_TestNames` | テストの名前(Test<型>_<メソッドか場面>)と、DB のテストの build タグを確かめる。 |  |

## watcher/src(3 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestVerifyCluster_Result` | ヘルスチェックと起動時の確認の結果(成功か失敗か)が、 クラスタの ID と DB の記録の照合で決まることを確かめる。 |  |
| `TestIsHealthcheck_Args` | healthcheck の引数のときだけ true になることを確かめる。 |  |
| `TestHealthcheck_WithoutTelemetry` | ヘルスチェックのときだけ、監視のデータを送らない設定になることを確かめる。 ヘルスチェックのプロセスが、動いているリーダーと同じ名前で gauge の 0 を送り、値を乱さないため。 |  |

## watcher/src/cluster(19 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestClient_VersionRunning` | 消えている途中の Pod も残っているとみなし、終わった Pod と別の版は数えないことを確かめる。 |  |
| `TestExitCollector_Reason` | 終わり方ごとの理由を確かめる。 |  |
| `TestExitCollector_Changes` | 同じ終了を何度も足さず、消えた Pod と、コンテナの記録が無い失敗も残すことを確かめる。 |  |
| `TestExitCollector_LostAfterRestart` | 前に再起動した Instance が、動いていると記録されたまま失敗になっても、 古い終了とは別に、終わりが残ることを確かめる(ノードが消えたときなど)。 |  |
| `TestClient_ObserveJob` | Job の条件と、終わった Pod の終了コードを読むこと、持ち主の違うものは失敗にすることを確かめる。 |  |
| `TestClient_ObserveRoute` | Ingress の世代を読むこと、読めない世代と持ち主の違うものの扱いを確かめる。 |  |
| `TestClient_Observe` | あるものと無いものを読み分けることと、読むだけであることを確かめる。 |  |
| `TestClient_ObserveErrors` | 読み込みの失敗を、無いことにせず返すことを確かめる。 |  |
| `TestClient_ObserveVolume` | PVC の容量と状態を読むこと、持ち主の違うものは失敗にすることを確かめる。 |  |
| `TestPodObservation_Codes` | Kubernetes の理由が、実行基盤の理由の code になり、対応が無いものは入らないことを確かめる。 |  |
| `TestPodObservation_Killed` | 終了コード 137 を、liveness が無く、消えている途中でも、追い出されたのでもないときだけ oom_killed とみなすことを確かめる。 |  |
| `TestPodObservation_Fields` | 版、再起動の回数の注釈、準備の時刻、動き始めた時刻を読むことを確かめる。 |  |
| `TestDeployment_Problem` | Deployment の条件から、上限超過と作成の失敗を見分け、消す側の失敗は見ないことを確かめる。 |  |
| `TestClient_ObserveWorkloadPods` | Pod の中身が様子に入ることと、Deployment のひな形の再起動の回数を読むことを確かめる。 |  |
| `TestClient_ObserveFailedPods` | 失敗で終わった Pod だけを、上限つきで、条件を付けて読むことと、読むだけであることを確かめる。 |  |
| `TestClient_ObserveWorkload` | Deployment と Pod の数を読み分けることと、読むだけであることを確かめる。 |  |
| `TestClient_ObserveWorkloadForeign` | 持ち主の違う Deployment を、無いものとして扱わず、失敗にすることを確かめる。 |  |
| `TestClient_ObserveWorkloadErrors` | 読めなかったとき(NotFound 以外)に失敗を返すことを確かめる。 |  |
| `TestClient_ObserveWorkloadFieldSelector` | Pod の一覧に、終わった Pod を除く条件(FieldSelector)を付けて送ることを確かめる。 偽の clientset は条件を見ないので、送った条件を reactor で確かめる。 |  |

## watcher/src/config(2 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestConfig_LoadRequiresDatabaseURL` | 接続文字列が無ければ起動を止めることを確かめる。 秘密の値で既定値を持たせないため、無いまま動き出さないようにする(conventions.md の「設定」)。 |  |
| `TestConfig_HistoryRetention` | 履歴を残す日数の既定と、不正な値を名前を出して断ることを確かめる。 |  |

## watcher/src/model(27 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestWorkload_EventOf` | 利用者から見て変わったときだけ、前と後の状態を持つ履歴ができることを確かめる。 |  |
| `TestJob_EventOf` | job の履歴が、台数を持たず、変わったときだけできることを確かめる。 |  |
| `TestJobObservation_Judge` | 成功、失敗、時間切れ、待っても直らない理由、Job が消えた場合、60 秒の端を確かめる。 |  |
| `TestJob_Matches` | 同じ判断は書かず、終わった判断は必ず書くこと、記録済みを見ないことを確かめる。 |  |
| `TestWorkloadObservation_JudgeSettled` | 反映が終わった後の判断(足りない状態が 60 秒続いたら degraded、直れば running)を確かめる。 |  |
| `TestWorkloadObservation_JudgeStable` | 同じ入力から同じ判断になることと、再起動した watcher が測り直さないことを確かめる。 |  |
| `TestWorkloadObservation_JudgeRestart` | 再起動の途中(古い注釈の Pod が準備できている)が running にならないことと、終わったら running になることを確かめる。 |  |
| `TestWorkload_ReadinessFailing` | readiness が通らない理由を付ける時刻の境界(30 秒と、猶予 + 間隔 × 回数の長い方)を確かめる。 |  |
| `TestReason_Order` | 理由が大事な順に並び、同じ code が1つにまとまり、知らない code が入らないことを確かめる。 |  |
| `TestWorkloadObservation_JudgeSettledLimit` | 反映の後の足りない状態の期限が、本当に入れ替えの途中のときだけ deploy_timeout_seconds になることを確かめる。 |  |
| `TestWorkloadObservation_JudgeSettledShortTimeout` | deploy_timeout_seconds が短くても、入れ替えの途中を 60 秒より早く失敗にしないことを確かめる。 |  |
| `TestWorkloadObservation_JudgeSettledSticky` | 反映の後に一度 degraded にしたら、入れ替えが始まって期限が伸びても、 使える数が count に戻るまで degraded のままで、理由(instances_unavailable を含む)を引き継ぐことを確かめる。 |  |
| `TestWorkloadObservation_JudgeRollout` | 反映の途中の判断(時間切れ、待っても直らない理由、時間を測り始める時刻)を確かめる。 |  |
| `TestWorkloadObservation_JudgeTenantNotReady` | Tenant が ready になるまで、時間を測り始めないことを確かめる。 |  |
| `TestWorkloadObservation_JudgeStopping` | 止める途中(count が 0 で、まだ stopped でない)を失敗にしないことを確かめる。 |  |
| `TestWorkloadObservation_JudgeRolloutEnd` | 入れ替えの終わりぎわ(全台が Ready で 10 秒たっていないだけ)を degraded にしないことを確かめる。 |  |
| `TestWorkloadObservation_JudgeDegradedSticky` | 一度 degraded にしたら、全台が使えるか generation が変わるまで degraded のままで、 待っても直らない理由は別の理由が見つかった回でも残ることを確かめる。 |  |
| `TestIngressObservation_Judge` | 今の世代の Ingress があるときだけ ready にすることを確かめる。 |  |
| `TestTenantObservation_Judge` | Kubernetes の様子から状態を判断する決まりを確かめる。 |  |
| `TestTenant_Matches` | DB の状態と判断が同じかの比べ方を確かめる。 |  |
| `TestClaimObservation_Judge` | ready、resizing、理由、失われた場合を確かめる。 |  |
| `TestClaimObservation_JudgeGone` | 使えていた PVC が無くなったら creating に戻すことを確かめる。 |  |
| `TestVolume_Matches` | 同じ判断は書かないことと、行うことの決め方を確かめる。 |  |
| `TestWorkloadObservation_Judge` | 様子から status、ready_count、observed_spec_version、observed_generation が決まることを確かめる。 |  |
| `TestWorkloadObservation_JudgeKeepsObservedVersion` | 反映が終わっていないとき、すでに DB にある反映済みの版を変えないことを確かめる。 |  |
| `TestWorkload_Matches` | DB にある状態が判断と同じときだけ「書かない」と判断することを確かめる。 |  |
| `TestWorkload_Action` | Tenant が削除中なら何もせず、削除を受け付けていれば消え終わりを見ることを確かめる。 |  |

## watcher/src/repository(17 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIKeyRepository_Revoke` | 今の版の鍵と、反映の途中の鍵を使えなくしないことを確かめる。 | 使う |
| `TestWorkloadRepository_UpdateStateEvent` | 状態と履歴を一緒に書き、前の状態が今の行と違えば、どちらも書かないことを確かめる。 | 使う |
| `TestHistoryRepository_RecordExit` | 同じ終了を1行にし、行の無い Workload の終了は何もしないことを確かめる。 | 使う |
| `TestHistoryRepository_Prune` | 古いものと、Workload ごとの件数を超えたものだけを消すことを確かめる。 | 使う |
| `TestWorkloadRepository_Jobs` | job の読み込みと、結果の記録(記録した行は変えない)を確かめる。 | 使う |
| `TestRouteRepository_Operations` | 状態の書き込み、古い判断で上書きしないこと、削除を受け付けた行だけを消すことを確かめる。 | 使う |
| `TestTenantRepository_List` | 行を読めることを確かめる。 | 使う |
| `TestTenantRepository_UpdateStatus` | 状態と理由だけを書き、runner の列に触れないことを確かめる。 | 使う |
| `TestTenantRepository_UpdateStatusConstraint` | 決まっていない状態の値を DB が断ることを確かめる。 | 使う |
| `TestTenantRepository_Delete` | 行を消せることを確かめる。 | 使う |
| `TestVolumeRepository_Operations` | 状態の書き込みと、削除を受け付けた行だけを消すことを確かめる。 | 使う |
| `TestWorkloadRepository_List` | 行を読めることを確かめる。まだ一度も見ていない状態は NULL のまま。 | 使う |
| `TestWorkloadRepository_ListJudgementColumns` | 判断に使う列(再起動の回数、Tenant の ready、readiness、settled_generation、unready_since)を読むことを確かめる。 | 使う |
| `TestWorkloadRepository_UpdateState` | 状態の列を1回の更新で書き、runner の列に触れないことを確かめる。 | 使う |
| `TestWorkloadRepository_Delete` | 削除を受け付けた行だけを消し、受け付けていない行は消さないことを確かめる。 | 使う |
| `TestWorkloadRepository_UpdateStateStale` | 新しい generation の判断が書かれた後は、古い generation の判断で上書きしないことを確かめる。 | 使う |
| `TestWorkloadRepository_ListScope` | job を読まないことと、Tenant が削除中の行を、そう分かる形で読むことを確かめる。 | 使う |

## watcher/src/service(16 本)

| テスト | 確かめること | DB |
|---|---|---|
| `TestAPIKeyStep_Run` | 動いている版と読めない版の鍵を残し、ほかを使えなくすることを確かめる。 |  |
| `TestInstanceExitStep_Run` | 1件書けなくても残りを書き、書けたものだけを済みにすることを確かめる。 |  |
| `TestHistoryCleanupStep_Run` | 間隔ごとに保存期間より古いものを消し、失敗したら次の回でやり直すことを確かめる。 |  |
| `TestWorkloadStep_Event` | 状態を書くときに、履歴の1件も一緒に渡すことを確かめる。 |  |
| `TestJobStep_Run` | 記録、行の削除(Job も Pod も無いときだけ)、読めないときに残すことを確かめる。 |  |
| `TestRouteStep_Run` | 記録と、Ingress が無くなってから行を消すこと、読めなければ残すことを確かめる。 |  |
| `TestStep_RunFor` | 変わった1つだけを読み、関係の無い種類では何も読まないことを確かめる。 |  |
| `TestExitQueue_Pending` | 足すと知らせが届き、同じ終了を1つにまとめ、書けたものだけが除かれることを確かめる。 |  |
| `TestWorkloadStep_StaleCache` | 写しが古くても、API を読み直してから書くことと、変わりが無ければ API を読まないことを確かめる。 |  |
| `TestTenantStep_Run` | 状態の書き戻しと、行の削除の手順を確かめる。 |  |
| `TestTenantStep_RunFailures` | 失敗しても他の Tenant を止めないことを確かめる。 |  |
| `TestVolumeStep_Run` | 記録と、PVC が無くなってから行を消すこと、読めなければ残すことを確かめる。 |  |
| `TestWorkloadStep_RunWritesJudgedState` | 判断した状態を、行を読んだときの generation つきで書くことと、同じなら書かないことを確かめる。 |  |
| `TestWorkloadStep_RunDelete` | 削除を受け付けた行を、Deployment が無いときだけ消すことを確かめる。 |  |
| `TestWorkloadStep_RunFailures` | 1つの失敗で他を止めないことと、一覧が読めなければ何もしないことを確かめる。 |  |
| `TestWorkloadStep_RunFailedPods` | 足りていない間だけ追い出された Pod を読んで判断し直すことと、読めなければ書かずに失敗することを確かめる。 |  |
