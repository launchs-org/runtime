<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->

# logger のコード

最終更新: 2026-12-25 17:39 JST

[← コードの索引](README.md)

- [logger/src](#loggersrc)
- [logger/src/config](#loggersrcconfig)
- [logger/src/controller](#loggersrccontroller)
- [logger/src/model](#loggersrcmodel)
- [logger/src/repository](#loggersrcrepository)
- [logger/src/service](#loggersrcservice)

## logger/src

logger のエントリーポイント

### [healthcheck.go](../../../logger/src/healthcheck.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `isHealthcheck` | 関数 | コンテナのヘルスチェック(`logger healthcheck`)として起動されたかを返す |
| `healthcheck` | 関数 | 動いている自分自身の GET /healthz を呼び、200 が返るかを確かめる |

### [main.go](../../../logger/src/main.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `main` | 関数 | プログラムの開始地点 |
| `run` | 関数 | 起動処理の本体 |
| `serve` | 関数 | HTTP サーバーとリーダーの仕事を動かし、停止の指示か、どちらかのエラーが来るまで待つ |

### [wire.go](../../../logger/src/wire.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `application` | 構造体 | 組み立てた部品一式 |
| `wire` | 関数 | 設定から部品を下の層から順に組み立てる |
| `settings` | 構造体 | 監視ができた後の組み立てに配る、検証済みの値 |
| `wireWithTelemetry` | 関数 | 監視ができた後の部品を組み立てる |
| `wireWithDatabase` | 関数 | DB に接続した後の部品(受け取り、リーダー、片付けの繰り返し)を組み立てる |
| `newServer` | 関数 | タイムアウトを設定した HTTP サーバーを作る |
| `application.close` | メソッド | 組み立てた部品が持つ接続を閉じる |

## logger/src/config

環境変数から logger の設定を読み込む

### [config.go](../../../logger/src/config/config.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Config` | 構造体 | logger の設定値をまとめた構造体 |
| `Access` | 構造体 | アクセスログの設定 |
| `Load` | 関数 | 環境変数を読み込んで Config を返す |
| `loadAccess` | 関数 | アクセスログの設定を読む |
| `positiveInt` | 関数 | 1 以上の整数の環境変数を読む |
| `getEnv` | 関数 | 環境変数の値を返す |

## logger/src/controller

logger の HTTP の入出力を担当する

### [error.go](../../../logger/src/controller/error.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `errorBody` | 構造体 | エラーの応答の形 {error: {code, message}}(runner と同じ形) |
| `errorContent` | 構造体 | エラーの応答の中身 |
| `writeJSON` | 関数 | 値を JSON にして返す |
| `writeError` | 関数 | エラーを決まった形で返す |

### [health.go](../../../logger/src/controller/health.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `DatabasePinger` | interface | DB に接続できるかを確かめる |
| `HealthController` | 構造体 | GET /healthz を担当する |
| `NewHealthController` | 関数 | HealthController を作る |
| `HealthController.handle` | メソッド | DB に接続できれば 200、できなければ 503 を返す |

### [ingest.go](../../../logger/src/controller/ingest.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Authenticator` | interface | 送られた鍵を確かめる(service.AuthService) |
| `Ingester` | interface | 受け取った Raw の並びを検証して書く(service.IngestService と service.AccessService) |
| `IngestGate` | 構造体 | 同時に処理する本文の数を抑える |
| `NewIngestGate` | 関数 | IngestGate を作る |
| `IngestController` | 構造体 | 受け取り(POST /ingest と POST /ingest/access)を担当する |
| `NewIngestController` | 関数 | IngestController を作る |
| `IngestGate.acquire` | メソッド | 本文を処理する枠を取る |
| `IngestController.handle` | メソッド | 本文を読んで書く |
| `classifyBodyError` | 関数 | 本文を読めなかった理由を、応答の番号と code に分ける |
| `decodeEntries` | 関数 | 本文の JSON の配列を1件ずつ読む |

### [refusal.go](../../../logger/src/controller/refusal.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RefusalWarner` | 構造体 | 断った応答(401、413、400、503)を、間引いた警告にしてログに出す |
| `NewRefusalWarner` | 関数 | RefusalWarner を作る |
| `RefusalWarner.Refused` | メソッド | 断ったことを1件数える |

### [router.go](../../../logger/src/controller/router.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `NewRouter` | 関数 | URL とハンドラーの対応表を作る |
| `notFound` | 関数 | 知らないパスに 404 を返す |

## logger/src/model

logger だけが使うモデルを持つ

### [access.go](../../../logger/src/model/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RawAccess` | 構造体 | 入口のアクセスログの1件 |
| `RouteOwner` | 構造体 | Route の持ち主と、向け先 |
| `Access` | 構造体 | 検証を通った1件のアクセス |
| `AccessPolicy` | 構造体 | 受け取った1件を Access にする決まり |
| `NewAccessPolicy` | 関数 | AccessPolicy を作る |
| `AccessPolicy.Retention` | メソッド | 保存期間を返す |
| `AccessPolicy.Build` | メソッド | 受け取った1件を検証して Access にする |
| `idFromName` | 関数 | 実行基盤が付けた名前(先頭の印と UUID)から ID を読む |
| `AccessPolicy.clientIP` | メソッド | 接続元の並びを後ろから見て、自分たちの中継でない、最初の1つを返す |
| `AccessPolicy.isProxy` | メソッド | 自分たちの中継の範囲かを返す |
| `clip` | 関数 | DB に入らない値を除き、limit バイトを超えたら、文字の途中で切らずに切る |

### [day.go](../../../logger/src/model/day.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Day` | 構造体 | 日ごと(UTC)のパーティションの1日分 |
| `NewDay` | 関数 | ある時刻が属する日(UTC)を返す |
| `ParsePartitionName` | 関数 | table の子の表の名前から日を読む |
| `Day.PartitionName` | メソッド | table の、この日の子の表の名前(logs_YYYYMMDD など)を返す |
| `Day.Start` | メソッド | その日の始まり(含む)を返す |
| `Day.End` | メソッド | その日の終わり(含まない。次の日の始まり)を返す |
| `Day.AddDays` | メソッド | 日数だけ進めた(負なら戻した)日を返す |
| `Day.RangeSQL` | メソッド | 子の表を作る文の範囲(FROM と TO の値)を返す |
| `Day.String` | メソッド | 日付(YYYYMMDD)を返す |

### [entry.go](../../../logger/src/model/entry.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `DropReason` | 関数 | 1件を捨てた理由を、メトリクスの値にできる固定の文字列にして返す |
| `RawEntry` | 構造体 | Fluent Bit が送ってくる1件 |
| `Entry` | 構造体 | 検証を通った1行のログ |
| `Entry.Truncated` | メソッド | 長すぎて切った行かを返す(メトリクスに数える) |
| `EntryPolicy` | 構造体 | 受け取った1件を Entry にする決まり(行の長さと保存期間) |
| `NewEntryPolicy` | 関数 | 決まりを作る |
| `EntryPolicy.Build` | メソッド | 受け取った1件を検証して Entry にする |
| `EntryPolicy.resolveTime` | メソッド | 行の時刻を決める |
| `EntryPolicy.fitMessage` | メソッド | 行が上限を超えていれば、文字の途中で切らずに切って、印を付ける |
| `sanitize` | 関数 | PostgreSQL の text に入らない値を取り除く |
| `normalizeUUID` | 関数 | UUID の形(8-4-4-4-12 の 16 進数)なら、小文字にして返す |
| `IngestResult` | 構造体 | 受け取った1つの本文の結果 |

### [retention.go](../../../logger/src/model/retention.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Retention` | 構造体 | ログの保存期間 |
| `NewRetention` | 関数 | 保存期間(日)を作る |
| `Retention.Days` | メソッド | 保存期間(日)を返す |
| `Retention.Cutoff` | メソッド | これより古いログは保存しない、という時刻を返す |
| `Retention.Expired` | メソッド | その日の全部が保存期間より古いか(パーティションを丸ごと捨ててよいか)を返す |
| `Retention.Keeps` | メソッド | その日のパーティションを、いま作ってよい(保存期間の中で、受け付ける時刻より先ではない)かを返す |
| `Retention.MissingDays` | メソッド | 書く行の時刻の日のうち、いま作ってよい日(保存期間の中)を、重複なしで返す |

## logger/src/repository

logger が使う DB の操作を持つ

### [access.go](../../../logger/src/repository/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `AccessRepository` | 構造体 | アクセスログの書き込みと、Route の持ち主の読み込みを持つ |
| `NewAccessRepository` | 関数 | AccessRepository を作る |
| `accessColumns` | 構造体 | logger が書く access_logs の列を、列ごとの配列(文字列表現)にしたもの(id は DB が決める) |
| `accessColumns.TableName` | メソッド | 書くテーブルの名前を返す(列を書くサービスの確認が、この型を logger の書く表として読む) |
| `accessColumns.add` | メソッド | 1行を各列に足す |
| `AccessRepository.InsertAccesses` | メソッド | まとめて書く |
| `routeOwnerView` | 構造体 | routes から読む、Route の持ち主 |
| `AccessRepository.RouteOwners` | メソッド | ids のうち、ある Route の持ち主を返す |

### [log.go](../../../logger/src/repository/log.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogRepository` | 構造体 | ログの書き込みを持つ |
| `NewLogRepository` | 関数 | LogRepository を作る |
| `LogRepository.Insert` | メソッド | まとめて書く |

### [log_row.go](../../../logger/src/repository/log_row.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `arrayLiteral` | 型 | PostgreSQL の配列の文字列表現({"a","b"}) |
| `logColumns` | 構造体 | logger が書く logs の列を、列ごとの配列(文字列表現)にしたもの(id と xid は DB が決める) |
| `newLogColumns` | 関数 | capacity 行分の入れ物を作る |
| `logColumns.add` | メソッド | 1行を各列に足す |
| `logColumns.TableName` | メソッド | 書くテーブルの名前を返す(列を書くサービスの確認が、この型を logger の書く表として読む) |
| `literal` | 関数 | 値の並びを PostgreSQL の配列の文字列表現にする |

### [partitioned_table.go](../../../logger/src/repository/partitioned_table.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PartitionedTable` | 構造体 | 日ごと(UTC)のパーティションに分けた表の、子の表と古い行の片付けを持つ |
| `NewPartitionedTable` | 関数 | PartitionedTable を作る |
| `PartitionedTable.TableName` | メソッド | 親の表の名前を返す |
| `PartitionedTable.isMissingPartition` | メソッド | エラーが「行の日のパーティションが無い」ことかを返す |
| `PartitionedTable.EnsurePartitions` | メソッド | 日ごとの子の表を、無いものだけ作る |
| `PartitionedTable.limitLockWait` | メソッド | このトランザクションの、ロックを待つ上限を決める |
| `PartitionedTable.ListPartitions` | メソッド | 子の表のうち、名前が日の形(&lt;表&gt;_YYYYMMDD)のものの日を返す |
| `PartitionedTable.DropPartition` | メソッド | 日の子の表を丸ごと捨てる |
| `PartitionedTable.OrphanedTenants` | メソッド | この表にあって tenants に無い Tenant の ID を返す |
| `PartitionedTable.DeleteTenantLogs` | メソッド | Tenant のログを limit 行まで消し、消した行の数を返す |
| `PartitionedTable.DatabaseTime` | メソッド | DB の今の時刻を返す |

## logger/src/service

logger の手順を組み立てる

### [access.go](../../../logger/src/service/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `AccessWriter` | interface | アクセスログをまとめて書き、Route の持ち主を読む(repository.AccessRepository) |
| `AccessService` | 構造体 | 入口から届いたアクセスログを検証して書く |
| `NewAccessService` | 関数 | AccessService を作る |
| `AccessService.Ingest` | メソッド | 受け取ったものを検証し、通ったものを1回で書く |
| `AccessService.owned` | メソッド | DB にある Route のものだけを、持ち主を入れて返す |
| `AccessService.write` | メソッド | 書く |

### [access_limiter.go](../../../logger/src/service/access_limiter.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `AccessLimiter` | 構造体 | 1 つの Route が 1 分に残せるアクセスログの数を抑える |
| `minuteCount` | 構造体 | ある 1 分の、Route ごとの数 |
| `NewAccessLimiter` | 関数 | AccessLimiter を作る |
| `AccessLimiter.Reserve` | メソッド | 上限に収まるものだけを、順番のまま返し、数に入れる |
| `AccessLimiter.Release` | メソッド | 書けなかったものを数から戻す(送り直されたとき、二重に数えないため) |

### [auth.go](../../../logger/src/service/auth.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `AuthService` | 構造体 | 受け取りに送られた鍵(LOGGER_INGEST_KEY)を確かめる |
| `NewAuthService` | 関数 | AuthService を作る |
| `AuthService.Authenticate` | メソッド | 送られた鍵が正しいかを返す |

### [ingest.go](../../../logger/src/service/ingest.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogWriter` | interface | ログをまとめて書く(repository.LogRepository) |
| `IngestObserver` | interface | 受け取りの結果を数える(メトリクス) |
| `IngestService` | 構造体 | Fluent Bit から届いたログを検証して書く |
| `NewIngestService` | 関数 | IngestService を作る |
| `IngestService.Ingest` | メソッド | 受け取った行を検証し、通ったものを1回で書く |
| `IngestService.build` | メソッド | 1件ずつ検証する |
| `IngestService.write` | メソッド | 書く |
| `oldest` | 関数 | 行のうち、いちばん古い時刻を返す |
| `times` | 関数 | 行の時刻を並べて返す |

### [maintenance.go](../../../logger/src/service/maintenance.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PartitionManager` | interface | パーティションの作成と一覧と削除、消した Tenant のログの削除を持つ(repository.LogRepository) |
| `PartitionStep` | 構造体 | 先の日のパーティションを作る(リーダーだけが行う) |
| `NewPartitionStep` | 関数 | PartitionStep を作る |
| `PartitionStep.Name` | メソッド | 仕事の名前を返す |
| `PartitionStep.Run` | メソッド | 今日から aheadDays 日先までのパーティションを、無ければ作る |
| `ExpireStep` | 構造体 | 保存期間を過ぎた日のパーティションを丸ごと捨てる(リーダーだけが行う) |
| `NewExpireStep` | 関数 | ExpireStep を作る |
| `ExpireStep.Name` | メソッド | 仕事の名前を返す |
| `ExpireStep.Run` | メソッド | 日の全部が保存期間より古いパーティションだけを捨てる |
| `OrphanStep` | 構造体 | 消えた Tenant のログを、Tenant ごとに小さく分けて消す(リーダーだけが行う) |
| `NewOrphanStep` | 関数 | OrphanStep を作る |
| `OrphanStep.Name` | メソッド | 仕事の名前を返す |
| `OrphanStep.Run` | メソッド | tenants に無い Tenant のログを、消し終わるか、時間の上限になるまで消す |
| `cleanOrphans` | 関数 | 1つの表から、消えた Tenant のログを消す |

### [metrics.go](../../../logger/src/service/metrics.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `IngestMetrics` | 構造体 | 受け取りのメトリクスを OTel に出す(IngestObserver の実装) |
| `NewIngestMetrics` | 関数 | メトリクスを作る |
| `IngestMetrics.Received` | メソッド | 受け取った件数を数える |
| `IngestMetrics.Dropped` | メソッド | 捨てた件数を、理由ごとに数える |
| `IngestMetrics.Truncated` | メソッド | 切った件数を数える |
| `IngestMetrics.WriteFailed` | メソッド | 書き込みの失敗を数える |
| `IngestMetrics.Written` | メソッド | 書き込みにかかった時間と遅れを記録する |
