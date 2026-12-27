<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->

# runner のコード

最終更新: 2026-12-27 02:52 JST

[← コードの索引](README.md)

- [runner/src](#runnersrc)
- [runner/src/access/controller](#runnersrcaccesscontroller)
- [runner/src/access/model](#runnersrcaccessmodel)
- [runner/src/access/repository](#runnersrcaccessrepository)
- [runner/src/access/service](#runnersrcaccessservice)
- [runner/src/api_key/model](#runnersrcapi_keymodel)
- [runner/src/api_key/repository](#runnersrcapi_keyrepository)
- [runner/src/api_key/service](#runnersrcapi_keyservice)
- [runner/src/base/auth](#runnersrcbaseauth)
- [runner/src/base/rule](#runnersrcbaserule)
- [runner/src/base/table](#runnersrcbasetable)
- [runner/src/base/web](#runnersrcbaseweb)
- [runner/src/cluster](#runnersrccluster)
- [runner/src/config](#runnersrcconfig)
- [runner/src/controller](#runnersrccontroller)
- [runner/src/history/controller](#runnersrchistorycontroller)
- [runner/src/history/model](#runnersrchistorymodel)
- [runner/src/history/repository](#runnersrchistoryrepository)
- [runner/src/history/service](#runnersrchistoryservice)
- [runner/src/log/controller](#runnersrclogcontroller)
- [runner/src/log/model](#runnersrclogmodel)
- [runner/src/log/repository](#runnersrclogrepository)
- [runner/src/log/service](#runnersrclogservice)
- [runner/src/registry](#runnersrcregistry)
- [runner/src/route/controller](#runnersrcroutecontroller)
- [runner/src/route/model](#runnersrcroutemodel)
- [runner/src/route/repository](#runnersrcrouterepository)
- [runner/src/route/service](#runnersrcrouteservice)
- [runner/src/tenant/controller](#runnersrctenantcontroller)
- [runner/src/tenant/model](#runnersrctenantmodel)
- [runner/src/tenant/repository](#runnersrctenantrepository)
- [runner/src/tenant/service](#runnersrctenantservice)
- [runner/src/usage/controller](#runnersrcusagecontroller)
- [runner/src/usage/model](#runnersrcusagemodel)
- [runner/src/usage/repository](#runnersrcusagerepository)
- [runner/src/usage/service](#runnersrcusageservice)
- [runner/src/volume/controller](#runnersrcvolumecontroller)
- [runner/src/volume/model](#runnersrcvolumemodel)
- [runner/src/volume/repository](#runnersrcvolumerepository)
- [runner/src/volume/service](#runnersrcvolumeservice)
- [runner/src/workload/cluster](#runnersrcworkloadcluster)
- [runner/src/workload/controller](#runnersrcworkloadcontroller)
- [runner/src/workload/model](#runnersrcworkloadmodel)
- [runner/src/workload/repository](#runnersrcworkloadrepository)
- [runner/src/workload/service](#runnersrcworkloadservice)

## runner/src

runner のエントリーポイント

### [healthcheck.go](../../../runner/src/healthcheck.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `isHealthcheck` | 関数 | コンテナのヘルスチェック(`runner healthcheck`)として起動されたかを返す |
| `healthcheck` | 関数 | 動いている自分自身の GET /healthz を呼び、200 が返るかを確かめる |

### [main.go](../../../runner/src/main.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `main` | 関数 | プログラムの開始地点 |
| `run` | 関数 | 起動処理の本体 |
| `serve` | 関数 | HTTP サーバーを起動し、停止の指示かサーバーのエラーが来るまで待つ |

### [wire.go](../../../runner/src/wire.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `settings` | 構造体 | 組み立ての間、部品に配る共通の入力 |
| `application` | 構造体 | 組み立てた部品一式 |
| `wire` | 関数 | 設定から部品を下の層から順に組み立てる |
| `wireWithTelemetry` | 関数 | 監視ができた後の部品を組み立てる |
| `wireWithDatabase` | 関数 | DB に接続した後の部品を組み立てる |
| `wireWorkloads` | 関数 | Workload(Spec を含む)と Instance の機能を組み立てる |
| `wireTenants` | 関数 | Tenant の機能を組み立てる |
| `wireVolumes` | 関数 | Volume の機能を組み立てる |
| `wireRoutes` | 関数 | Route の機能を組み立てる |
| `wireHistory` | 関数 | 状態の履歴の機能を組み立てる |
| `wireUsage` | 関数 | 使用量の機能を組み立てる |
| `wireAccesses` | 関数 | アクセスログの機能を組み立てる |
| `newServer` | 関数 | タイムアウトを設定した HTTP サーバーを作る |
| `application.close` | メソッド | 組み立てた部品が持つ接続を閉じる |
| `application.closeDatabases` | メソッド | DB の接続を閉じる |

### [wire_follow.go](../../../runner/src/wire_follow.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `wireLogs` | 関数 | ログの機能を組み立てる |
| `wireLogFollows` | 関数 | ログの追尾を組み立てる |
| `isFollow` | 関数 | ログの追尾の呼び出しかを返す |

## runner/src/access/controller

アクセスログの API の入出力を担当する

### [access.go](../../../runner/src/access/controller/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `AccessService` | interface | controller が必要とするアクセスログの手順(service.AccessService が満たす) |
| `AccessController` | 構造体 | アクセスログの API を担当する |
| `NewAccessController` | 関数 | AccessController を作る |
| `AccessController.Routes` | メソッド | アクセスログの API の一覧を返す |
| `accessResponse` | 構造体 | アクセスログの1件の応答(runner/docs/openapi.yaml の AccessLogEntry) |
| `AccessController.list` | メソッド | GET /api/v1/routes/{route_id}/access-logs |
| `writeAccessError` | 関数 | エラーを応答にする |

## runner/src/access/model

アクセスログの1件と、一覧の条件、続きの位置を持つ

### [access.go](../../../runner/src/access/model/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Entry` | 構造体 | 保存されている1件のアクセス |
| `Cursor` | 構造体 | 一覧の続きの位置 |
| `Cursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodeCursor` | 関数 | Encode した文字列を元に戻す |
| `validTime` | 関数 | DB に渡せる範囲の時刻かを返す |
| `QueryInput` | 構造体 | 一覧の絞り込みの、まだ検証していない値 |
| `Query` | 構造体 | 検証を通った一覧の条件 |
| `ParseRouteID` | 関数 | 文字列を Route の ID として読む |
| `NewQuery` | 関数 | 入力を検証して Query にする |
| `parseStatus` | 関数 | 番号の絞り込みを、範囲にする |
| `parseTime` | 関数 | RFC 3339 の時刻を読む |
| `Page` | 構造体 | 一覧の1ページ分 |
| `NewPage` | 関数 | limit より1件多く読んだ結果から、1ページを作る |

## runner/src/access/repository

logger が書いた access_logs テーブルを読む

### [access.go](../../../runner/src/access/repository/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `accessView` | 構造体 | access_logs から読む行 |
| `AccessRepository` | 構造体 | access_logs を読む |
| `NewAccessRepository` | 関数 | AccessRepository を作る |
| `AccessRepository.CheckRoute` | メソッド | Route があるかを確かめる(削除中でもよい) |
| `AccessRepository.List` | メソッド | 条件に合うものを、新しい順に、続きがあるかを知るため query.Limit より1件多く返す |
| `filtered` | 関数 | 条件に合うものを新しい順に読む問い合わせを作る |

## runner/src/access/service

アクセスログの一覧の手順を組み立てる

### [access.go](../../../runner/src/access/service/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `AccessStore` | interface | service が必要とするアクセスログの読み出し(repository が満たす) |
| `AccessService` | 構造体 | アクセスログの一覧の手順を組み立てる |
| `NewAccessService` | 関数 | AccessService を作る |
| `AccessService.List` | メソッド | Route のアクセスログを1ページ分返す |

## runner/src/api_key/model

API の鍵(PaaS の鍵と、Workload の鍵)の値を持つ

### [key.go](../../../runner/src/api_key/model/key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `APIKeyRecord` | 構造体 | DB から読んだ、使える Workload の鍵と、その版の権限 |
| `PaaSKey` | 構造体 | PaaS の鍵 |
| `NewPaaSKey` | 関数 | PaaS の鍵を作る |
| `PaaSKey.Matches` | メソッド | 送られた鍵が PaaS の鍵と同じかを返す |

## runner/src/api_key/repository

鍵の確認に要る行を読む

### [api_key.go](../../../runner/src/api_key/repository/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `apiKeyView` | 構造体 | 鍵の確認に要る列 |
| `APIKeyRepository` | 構造体 | Workload の鍵を読む |
| `NewAPIKeyRepository` | 関数 | APIKeyRepository を作る |
| `APIKeyRepository.Find` | メソッド | 使える鍵を ID で探す |
| `APIKeyRepository.Target` | メソッド | Workload の Tenant と name を返す(権限の対象かを確かめるため) |

## runner/src/api_key/service

API の鍵を確かめ、できる操作かと、呼びすぎていないかを判断する

### [auth.go](../../../runner/src/api_key/service/auth.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `APIKeyStore` | interface | Workload の鍵と、権限の対象を読む(repository が満たす) |
| `AuthService` | 構造体 | API に送られた鍵を確かめて、呼び出し元(Principal)を返し、できる操作かを確かめる |
| `NewAuthService` | 関数 | AuthService を作る |
| `AuthService.Authenticate` | メソッド | 鍵を確かめる |
| `AuthService.Authorize` | メソッド | 呼び出し元が Workload に action をしてよいかを確かめる |

### [limit.go](../../../runner/src/api_key/service/limit.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `keyUsage` | 構造体 | 1つの鍵の使い方 |
| `KeyLimiter` | 構造体 | Workload の鍵ごとに、呼び出し回数(トークンバケット)と、同時の追尾の数を制限する |
| `NewKeyLimiter` | 関数 | KeyLimiter を作る |
| `KeyLimiter.Allow` | メソッド | 呼び出しを1回数える |
| `KeyLimiter.StartFollow` | メソッド | 追尾の枠を1つ取る |
| `KeyLimiter.EndFollow` | メソッド | 追尾の枠を返す |
| `KeyLimiter.usage` | メソッド | 鍵の使い方を、今の時刻まで進めて返す |
| `KeyLimiter.sweep` | メソッド | しばらく使われていない鍵の分を捨てる |

## runner/src/base/auth

API を呼んだのが誰で、何をしてよいか(呼び出し元と権限)の値を持つ

### [context.go](../../../runner/src/base/auth/context.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `principalContextKey` | 構造体 | context に呼び出し元を入れるときの鍵 |
| `WithPrincipal` | 関数 | 鍵を確かめ終えた呼び出し元を context に入れる |
| `PrincipalFrom` | 関数 | context から呼び出し元を取り出す |

### [permission.go](../../../runner/src/base/auth/permission.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PermissionInput` | 構造体 | API で受け取った api_permissions の1項目 |
| `Permission` | 構造体 | Workload の鍵でできることの1つ |
| `Permission.Action` | メソッド | 許す操作を返す |
| `Permission.Workload` | メソッド | 対象の Workload の name か * を返す |
| `NewPermissions` | 関数 | api_permissions を確かめて作る |
| `RestorePermissions` | 関数 | DB から読んだ権限を戻す |
| `PermissionRecords` | 関数 | 権限を DB の形にする |
| `SamePermissions` | 関数 | 権限の一覧が、並び順を無視して同じかを返す |

### [principal.go](../../../runner/src/base/auth/principal.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `principalKind` | 型 | API を呼んだのが誰か(どの鍵か)の種類 |
| `Principal` | 構造体 | 認証を通った呼び出し元 |
| `NewPaaSPrincipal` | 関数 | PaaS の鍵で認証を通った呼び出し元を作る |
| `Principal.IsPaaS` | メソッド | PaaS の鍵で呼ばれたかを返す |

### [principal_workload.go](../../../runner/src/base/auth/principal_workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `NewWorkloadPrincipal` | 関数 | Workload の鍵で認証を通った呼び出し元を作る |
| `Principal.KeyID` | メソッド | Workload の鍵の ID を返す |
| `Principal.Allows` | メソッド | tenantID の中の name の Workload に、action ができるかを返す |
| `Principal.ReadableNames` | メソッド | tenantID の Workload の一覧で返してよい name を返す |

## runner/src/base/rule

どの機能の model も使う、入力の決まり(name、数の範囲、一覧の続き)と、そのエラーを持つ

### [action.go](../../../runner/src/base/rule/action.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Action` | 型 | Workload の鍵に許せる操作 |
| `Action.Valid` | メソッド | 知っている操作かを返す |

### [cluster_domain.go](../../../runner/src/base/rule/cluster_domain.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ClusterDomain` | 構造体 | クラスタの中の DNS のドメイン(多くは cluster.local) |
| `NewClusterDomain` | 関数 | 文字列から ClusterDomain を作る |
| `ClusterDomain.String` | メソッド | 文字列を返す |

### [cursor.go](../../../runner/src/base/rule/cursor.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `EncodeCursor` | 関数 | 作った順(created_at、id)の続きの位置を、中身を見せない文字列にする |
| `DecodeCursor` | 関数 | EncodeCursor の文字列を元に戻す |

### [image.go](../../../runner/src/base/rule/image.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ImageRef` | 型 | PaaS が送ったままのイメージ(タグのこともある) |
| `ImageRef.String` | メソッド | 文字列を返す |
| `ImageDigest` | 型 | レジストリに問い合わせて固定した、digest 付きのイメージ(repo@sha256:...) |
| `ImageDigest.String` | メソッド | 文字列を返す |
| `RegistryAuth` | 構造体 | 非公開のレジストリからイメージを取る認証情報(Spec の image_pull_auth) |

### [input.go](../../../runner/src/base/rule/input.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `FieldProblem` | 構造体 | 入力の1つの項目の不正 |
| `InputError` | 構造体 | 入力が決まりを破っていることを表す(API では 400 invalid_request) |
| `InputError.Error` | メソッド | 項目ごとの理由をつないだ文を返す |
| `NewInputError` | 関数 | 1つの項目の不正から InputError を作る |
| `Problems` | 構造体 | 入力の不正を集める入れ物 |
| `Problems.Add` | メソッド | 項目の不正を1つ足す |
| `Problems.Len` | メソッド | 集めた不正の数を返す |
| `Problems.Err` | メソッド | 集めた不正から error を作る |
| `Range` | 関数 | 値が minimum 以上 maximum 以下かを確かめ、外れていれば理由を返す |

### [limits.go](../../../runner/src/base/rule/limits.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Limits` | 構造体 | PaaS が指定できる値の上限(dev-docs/concepts.md の「指定できる値の上限」) |

### [name.go](../../../runner/src/base/rule/name.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Name` | 関数 | name の決まりを破っている理由を返す |

### [tenant.go](../../../runner/src/base/rule/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ParseTenantID` | 関数 | 文字列を Tenant の ID として読む |

### [workload.go](../../../runner/src/base/rule/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ParseWorkloadID` | 関数 | 文字列を Workload の ID として読む |

## runner/src/base/table

どの機能の repository も使う、DB の読み書きの小さな部品を持つ

### [table.go](../../../runner/src/base/table/table.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `MissingAs` | 関数 | 行が無いときのエラー(gorm.ErrRecordNotFound)を missing に変え、他のエラーは action を付けて包む |
| `UTCPointer` | 関数 | 時刻の指す先を UTC にそろえる |

### [tenant.go](../../../runner/src/base/table/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantDeleting` | 関数 | Tenant が削除中かを返す |

### [workload.go](../../../runner/src/base/table/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadTenant` | 関数 | Workload がどの Tenant のものかを返す |

## runner/src/base/web

どの機能の controller も使う、HTTP の読み書きと、エラーの応答の形を持つ

### [common.go](../../../runner/src/base/web/common.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Route` | 構造体 | 1つの API |
| `NextCursor` | 関数 | 次の cursor を応答の形にする |
| `TenantIDFrom` | 関数 | パスの tenant_id を読む |
| `WorkloadIDFrom` | 関数 | パスの workload_id を読む |
| `ListLimit` | 関数 | クエリの limit を読む |
| `WriteCommonError` | 関数 | どの機能でも起きるエラー(入力、cursor、権限、Tenant、Workload)を、HTTP の番号とエラーの形にする |

### [error.go](../../../runner/src/base/web/error.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ErrorBody` | 構造体 | エラーの応答の形 {error: {code, message, details}} |
| `ErrorContent` | 構造体 | エラーの応答の中身 |
| `FieldDetail` | 構造体 | 入力の不正(400)のときの、項目ごとの理由 |
| `LimitDetails` | 関数 | 入力の不正を details の形にする |
| `WriteError` | 関数 | エラーを決まった形で返す |

### [request.go](../../../runner/src/base/web/request.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RequestError` | 構造体 | 本文を読むときの失敗 |
| `RequestError.Error` | メソッド | エラーの文を返す(error の interface を満たすため) |
| `RequestError.Write` | メソッド | この失敗をエラーの応答として返す |
| `DecodeJSON` | 関数 | 本文の JSON を target に読み込む |
| `describeKind` | 関数 | Go の型を、JSON の言葉(文字列、整数など)で言い表す |
| `describeDecodeError` | 関数 | JSON の読み込みの失敗を、PaaS に分かる説明にする |

### [response.go](../../../runner/src/base/web/response.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WriteJSON` | 関数 | 値を JSON にして返す |

## runner/src/cluster

runner が使う Kubernetes の操作を持つ

### [client.go](../../../runner/src/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | runner の Kubernetes クライアント |
| `NewClient` | 関数 | Client を作る(この時点ではまだクラスタと通信しない) |
| `Client.Ping` | メソッド | Kubernetes に接続できるか(認証と権限が正しいか)を確かめる(GET /healthz) |

## runner/src/config

環境変数から runner の設定を読み込む

### [config.go](../../../runner/src/config/config.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Config` | 構造体 | runner の設定値をまとめた構造体 |
| `Load` | 関数 | 環境変数を読み込んで Config を返す |
| `ParseCIDRs` | 関数 | カンマ区切りの CIDR の一覧を読む |
| `loadDefaultQuota` | 関数 | Tenant の上限の既定値を環境変数から読む |
| `loadLimits` | 関数 | PaaS が指定できる値の上限を環境変数から読む(dev-docs/concepts.md の「指定できる値の上限」) |
| `positiveInt` | 関数 | 1 以上の整数の環境変数を読む |
| `getEnv` | 関数 | 環境変数の値を返す |

## runner/src/controller

HTTP の入出力を担当する

### [access.go](../../../runner/src/controller/access.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Authorizer` | interface | 呼び出し元がその Workload に操作をしてよいかを確かめる(api_key/service の AuthService が満たす) |
| `KeyLimiter` | interface | Workload の鍵ごとに、呼び出し回数と追尾の数を制限する(api_key/service の KeyLimiter が満たす) |
| `Access` | 構造体 | 認証と権限の確認に使う部品の一式 |
| `Access.workloadKeyRoutes` | メソッド | Workload の鍵で使える API だけの対応表を作る |
| `Access.require` | メソッド | パスの Workload に action をしてよいかを確かめてから、next を呼ぶ |
| `Access.limitFollow` | メソッド | ログの追尾なら、鍵ごとの同時の数と、1本の長さを制限する |
| `Access.requireAuth` | メソッド | Authorization: Bearer &lt;鍵&gt; を確かめ、呼び出し元を context に入れて、鍵の種類ごとの対応表に渡す |
| `Access.authenticate` | メソッド | 鍵を確かめる |
| `forbidden` | 関数 | Workload の鍵では使えない API に 403 を返す |

### [auth.go](../../../runner/src/controller/auth.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Authenticator` | interface | 送られた鍵を確かめる(api_key/service の AuthService) |
| `bearerToken` | 関数 | 要求の Authorization ヘッダーから鍵を取り出す |
| `unauthorized` | 関数 | 401 を返す |

### [health.go](../../../runner/src/controller/health.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `DatabasePinger` | interface | DB に接続できるかを確かめる |
| `ClusterPinger` | interface | Kubernetes に接続できるか(認証と権限が正しいか)を確かめる |
| `HealthController` | 構造体 | GET /healthz を担当する |
| `NewHealthController` | 関数 | HealthController を作る |
| `HealthController.handle` | メソッド | DB と Kubernetes に接続できれば 200、できなければ 503 を返す |

### [router.go](../../../runner/src/controller/router.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Feature` | interface | 自分の API の一覧を持つ機能(volume/controller など) |
| `NewRouter` | 関数 | URL とハンドラーの対応表を作る |
| `notFound` | 関数 | 知らないパスに 404 を返す |

## runner/src/history/controller

状態の履歴と、終わった Instance の API の入出力を担当する

### [history.go](../../../runner/src/history/controller/history.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `HistoryService` | interface | controller が必要とする履歴の手順(service.HistoryService が満たす) |
| `HistoryController` | 構造体 | 状態の履歴と、終わった Instance の API を担当する |
| `NewHistoryController` | 関数 | HistoryController を作る |
| `HistoryController.Routes` | メソッド | 履歴の API の一覧を返す |
| `workloadEventResponse` | 構造体 | 状態の履歴の1件の応答(runner/docs/openapi.yaml の WorkloadEvent) |
| `instanceExitResponse` | 構造体 | 終わった Instance の1件の応答(runner/docs/openapi.yaml の InstanceExit) |
| `HistoryController.listEvents` | メソッド | GET /api/v1/workloads/{workload_id}/events |
| `HistoryController.listExits` | メソッド | GET /api/v1/workloads/{workload_id}/instance-exits |
| `historyQueryFrom` | 関数 | パスとクエリから、履歴の一覧の条件を読む |

## runner/src/history/model

状態の履歴と、終わった Instance の記録の値と、一覧の条件を持つ

### [history.go](../../../runner/src/history/model/history.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadEvent` | 構造体 | 状態の履歴の1件 |
| `InstanceExit` | 構造体 | 終わった Instance の記録の1件 |
| `HistoryCursor` | 構造体 | 履歴の一覧の続きの位置 |
| `HistoryCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `HistoryQuery` | 構造体 | 履歴の一覧の条件 |
| `NewHistoryQuery` | 関数 | cursor を読んで条件を作る |
| `HistoryPage` | 構造体 | 履歴の一覧の1ページ分 |
| `NewHistoryPage` | 関数 | limit より1件多く読んだ行から、1ページを作る |

## runner/src/history/repository

watcher が書いた履歴のテーブルを読む

### [history.go](../../../runner/src/history/repository/history.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `workloadEventView` | 構造体 | workload_events から読む行 |
| `instanceExitView` | 構造体 | instance_exits から読む行 |
| `HistoryRepository` | 構造体 | 状態の履歴と、終わった Instance の記録を読む |
| `NewHistoryRepository` | 関数 | HistoryRepository を作る |
| `HistoryRepository.CheckWorkload` | メソッド | Workload があるかを確かめる |
| `HistoryRepository.ListEvents` | メソッド | 状態の履歴を新しい順に、続きがあるかを知るために Limit より1件多く返す |
| `HistoryRepository.ListExits` | メソッド | 終わった Instance の記録を、終わったのが新しい順に、Limit より1件多く返す |

## runner/src/history/service

履歴の一覧の手順を組み立てる

### [history.go](../../../runner/src/history/service/history.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `HistoryStore` | interface | 履歴の読み出し(repository が満たす) |
| `HistoryService` | 構造体 | 履歴の一覧の手順を組み立てる |
| `NewHistoryService` | 関数 | HistoryService を作る |
| `HistoryService.ListEvents` | メソッド | Workload の状態の履歴を1ページ分返す |
| `HistoryService.ListExits` | メソッド | Workload の終わった Instance の記録を1ページ分返す |

## runner/src/log/controller

ログの API の入出力を担当する

### [follow.go](../../../runner/src/log/controller/follow.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogFollowService` | interface | controller が必要とする追尾の手順(service.LogFollowService が満たす) |
| `eventStream` | 構造体 | Server-Sent Events の送り先(model.LogSink) |
| `eventStream.Position` | メソッド | 位置だけのイベントを送る |
| `eventStream.Entries` | メソッド | 行を1つずつのイベントにして送る |
| `eventStream.send` | メソッド | 応答を始めていなければ始めてから、送り切る |
| `LogController.follow` | メソッド | GET /api/v1/workloads/{workload_id}/logs?follow=true |

### [log.go](../../../runner/src/log/controller/log.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogService` | interface | controller が必要とするログの手順(service.LogService が満たす) |
| `LogController` | 構造体 | ログの API を担当する |
| `NewLogController` | 関数 | LogController を作る |
| `LogController.Routes` | メソッド | ログの API の一覧を返す |
| `logResponse` | 構造体 | ログの1行の応答(runner/docs/openapi.yaml の LogEntry) |
| `LogController.listByWorkload` | メソッド | GET /api/v1/workloads/{workload_id}/logs |
| `LogController.listByTenant` | メソッド | GET /api/v1/tenants/{tenant_id}/logs |
| `logInputFrom` | 関数 | クエリから絞り込みの値を読む |
| `writeLogPage` | 関数 | ログの1ページを返す |
| `newLogResponse` | 関数 | ログの1行を応答の形にする |

## runner/src/log/model

ログの行と、一覧と追尾の条件、続きの位置を持つ

### [follow.go](../../../runner/src/log/model/follow.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogPosition` | 構造体 | 追尾の位置 |
| `LogPosition.Encode` | メソッド | Last-Event-ID に使う、中身を見せない文字列にする |
| `LogPosition.After` | メソッド | position が other より後ろかを返す |
| `decodeLogPosition` | 関数 | Encode した文字列を元に戻す |
| `LogFollow` | 構造体 | 検証を通った追尾の条件 |
| `NewLogFollow` | 関数 | 追尾の条件を検証する |
| `LogBatch` | 構造体 | 追尾の1回の読み込みの結果 |
| `LogSink` | interface | 追尾の送り先(controller が満たし、service が使う) |

### [log.go](../../../runner/src/log/model/log.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogStream` | 型 | 標準出力か標準エラーか |
| `LogEntry` | 構造体 | 保存されている1行のログ |
| `LogCursor` | 構造体 | ログの一覧の続きの位置 |
| `LogCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodeLogCursor` | 関数 | Encode した文字列を元に戻す |
| `validLogTime` | 関数 | DB に渡せる範囲の時刻かを返す |
| `LogQueryInput` | 構造体 | ログの一覧の絞り込みの、まだ検証していない値 |
| `LogQuery` | 構造体 | 検証を通ったログの一覧の条件 |
| `NewLogQuery` | 関数 | 入力を検証して LogQuery にする |
| `checkLogFilters` | 関数 | 時刻と cursor 以外の絞り込みを確かめて、query に入れる |
| `parseLogTime` | 関数 | RFC 3339 の時刻を読む |
| `LogPage` | 構造体 | ログの一覧の1ページ分 |
| `NewLogPage` | 関数 | 読んだ向きの順に並んだ行から、応答の1ページを作る |

## runner/src/log/repository

logger が書いた logs テーブルを読む

### [log.go](../../../runner/src/log/repository/log.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `logView` | 構造体 | logs から読む行 |
| `LogRepository` | 構造体 | logs を読む |
| `NewLogRepository` | 関数 | LogRepository を作る |
| `LogRepository.WorkloadTenant` | メソッド | Workload がどの Tenant のものかを返す |
| `LogRepository.CheckTenant` | メソッド | Tenant があるかを確かめる(削除中でもよい) |
| `LogRepository.List` | メソッド | 条件に合う行を、読む向きの順に返す |

### [tail.go](../../../runner/src/log/repository/tail.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `tailView` | 構造体 | 追尾の読み込みの1行 |
| `LogTailRepository` | 構造体 | 追尾のために logs を読む |
| `NewLogTailRepository` | 関数 | LogTailRepository を作る |
| `LogTailRepository.Horizon` | メソッド | この番号より前のトランザクションがすべて終わっている、という番号を返す |
| `LogTailRepository.ReadAfter` | メソッド | after より後の行を (xid、id) の順に返す |
| `newLogBatch` | 関数 | 読んだ行を model の値にする |

## runner/src/log/service

ログの一覧と追尾の手順を組み立てる

### [follow.go](../../../runner/src/log/service/follow.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogTail` | interface | 追尾が必要とするログの読み出し(repository が満たす) |
| `FollowTiming` | 構造体 | 追尾の間隔 |
| `LogFollowSettings` | 構造体 | LogFollowService が使う部品 |
| `LogFollowService` | 構造体 | ログの追尾の手順を組み立てる |
| `NewLogFollowService` | 関数 | LogFollowService を作る |
| `LogFollowService.Close` | メソッド | すべての追尾を終わらせる |
| `LogFollowService.Follow` | メソッド | Workload のログを sink に送り続ける |
| `LogFollowService.acquire` | メソッド | 追尾の枠を1つ取る |
| `LogFollowService.release` | メソッド | 追尾の枠を返す |
| `tailState` | 構造体 | 1本の追尾の進み具合 |
| `LogFollowService.stream` | メソッド | 始まりの位置を送ってから、新しい行を読んで送り続ける |
| `LogFollowService.deliver` | メソッド | 読んだ結果を送り、位置を進める |
| `LogFollowService.start` | メソッド | 読み始める位置を決める |
| `LogFollowService.read` | メソッド | 上限の時間つきで1回読む |
| `LogFollowService.wait` | メソッド | 次に読むまで待つ |

### [follow_metrics.go](../../../runner/src/log/service/follow_metrics.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `FollowMetrics` | 構造体 | ログの追尾の数と時間を記録する |
| `NewFollowMetrics` | 関数 | FollowMetrics を作る |
| `FollowMetrics.opened` | メソッド | 追尾が始まったことを記録する |
| `FollowMetrics.closed` | メソッド | 追尾が終わったことと、つないでいた時間を記録する |

### [log.go](../../../runner/src/log/service/log.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LogStore` | interface | service が必要とするログの読み出し(repository が満たす) |
| `LogWorkloadReader` | interface | ログを読む前に Workload があるかと、どの Tenant のものかを確かめる操作 |
| `LogTenantReader` | interface | ログを読む前に Tenant があるかを確かめる操作 |
| `LogService` | 構造体 | ログの一覧の手順を組み立てる |
| `NewLogService` | 関数 | LogService を作る |
| `LogService.ListByWorkload` | メソッド | Workload のログを1ページ分返す |
| `LogService.ListByTenant` | メソッド | Tenant のログを1ページ分返す |
| `LogService.list` | メソッド | 条件どおりに読んで、1ページにする |

## runner/src/registry

コンテナレジストリへの問い合わせを持つ

### [guard.go](../../../runner/src/registry/guard.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `blockedPrefixes` | 関数 | インターネットの上の公開のアドレスではない範囲 |
| `globalIPv6` | 関数 | IPv6 で、インターネットの公開のアドレスとして割り当てられている範囲(2000::/3)を返す(グローバル変数を避けるため関数にする) |
| `Guard` | 構造体 | レジストリへの接続を、許した宛先だけに絞る |
| `NewGuard` | 関数 | Guard を作る |
| `Guard.Check` | メソッド | 接続しようとしている宛先(IP:ポート)を確かめる |
| `Guard.control` | メソッド | net.Dialer の Control に渡す関数 |
| `Guard.Transport` | メソッド | 接続の直前に宛先を確かめる通信路を作る |

### [registry.go](../../../runner/src/registry/registry.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | レジストリに問い合わせて、イメージを digest に固定する |
| `NewClient` | 関数 | Client を作る |
| `Client.Resolve` | メソッド | イメージを digest に固定した形(docker.io/library/nginx@sha256:...)にして返す |
| `Client.authOptions` | メソッド | 認証情報を使う問い合わせの設定を返す |
| `httpsOnlyAuth` | 構造体 | Authorization の付いた要求を、https でしか送らない通信路 |
| `httpsOnlyAuth.RoundTrip` | メソッド | 認証の付いた平文の要求を断り、それ以外を inner に渡す |
| `parseReference` | 関数 | イメージの書き方を、2つの読み方で確かめる |
| `pinned` | 関数 | レジストリの名前とリポジトリの名前に digest を付けた形にする |
| `classify` | 関数 | レジストリの失敗を、API で区別するエラーにする |

## runner/src/route/controller

Route の API の入出力を担当する

### [route.go](../../../runner/src/route/controller/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteService` | interface | controller が必要とする Route の手順(service.RouteService が満たす) |
| `RouteController` | 構造体 | Route の API を担当する |
| `NewRouteController` | 関数 | RouteController を作る |
| `RouteController.Routes` | メソッド | Route の API の一覧を返す(すべて PaaS の鍵だけ) |
| `createRouteRequest` | 構造体 | Route の作成の本文 |
| `retargetRouteRequest` | 構造体 | 付け替えの本文 |
| `routeResponse` | 構造体 | Route の応答(runner/docs/openapi.yaml の Route) |
| `newRouteResponse` | 関数 | Route を応答の形にする |
| `RouteController.create` | メソッド | POST /api/v1/tenants/{tenant_id}/routes |
| `RouteController.get` | メソッド | GET /api/v1/routes/{route_id} |
| `RouteController.list` | メソッド | GET /api/v1/tenants/{tenant_id}/routes |
| `RouteController.retarget` | メソッド | PATCH /api/v1/routes/{route_id} |
| `RouteController.remove` | メソッド | DELETE /api/v1/routes/{route_id} |
| `respondRoute` | 関数 | 手順の結果を、Route かエラーの応答にする |
| `routeIDFrom` | 関数 | パスの route_id を読む |
| `writeRouteError` | 関数 | Route に関わるエラーを HTTP の番号とエラーの形にする |

## runner/src/route/model

Route の値と、その中で決まる規則(host と path の形、付け替え、状態の判断)を持つ

### [address.go](../../../runner/src/route/model/address.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `newRouteHost` | 関数 | 公開するホスト名を確かめ、小文字にして返す |
| `newRoutePath` | 関数 | パスを確かめ、末尾の / を取って返す |

### [cursor.go](../../../runner/src/route/model/cursor.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteCursor` | 構造体 | Route の一覧の続きの位置 |
| `RouteCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodeRouteCursor` | 関数 | Encode した文字列を元に戻す |
| `RoutePage` | 構造体 | Route の一覧の1ページ分 |
| `RouteQuery` | 構造体 | Route の一覧の条件 |

### [route.go](../../../runner/src/route/model/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteStatus` | 型 | API で返す Route の状態 |
| `NewRouteID` | 関数 | 新しい Route の ID(UUID v7)を発行する |
| `ParseRouteID` | 関数 | 文字列を Route の ID として読む |
| `RouteInput` | 構造体 | API で受け取った Route の作成の要求 |
| `RouteChange` | 構造体 | API で受け取った付け替えの要求 |
| `RouteRecord` | 構造体 | DB の1行と Route を行き来するための値 |
| `Route` | 構造体 | クラスタの外からの HTTP の入口 |
| `NewRoute` | 関数 | 作成の要求を確かめて、Route を作る |
| `routeWorkloadID` | 関数 | 本文の workload_id を読む |
| `RestoreRoute` | 関数 | DB から読んだ行を Route に戻す |
| `Route.Record` | メソッド | DB に書くための値を返す |
| `Route.Status` | メソッド | API で返す状態を決める |
| `Route.Reason` | メソッド | 状態の理由を返す |
| `Route.Cursor` | メソッド | この Route を最後に返した一覧の続きの位置を返す |
| `Route.Retarget` | メソッド | 向け先を付け替える |
| `Route.RequestDelete` | メソッド | 削除を受け付けた印を付ける |

### [target.go](../../../runner/src/route/model/target.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteTarget` | 構造体 | Route の向け先にする Workload の、今の様子 |
| `RouteTarget.Accept` | メソッド | この Workload の port に Route を向けてよいかを確かめる |
| `hasHTTPPort` | 関数 | ports に、その name の http のポートがあるかを返す |

## runner/src/route/repository

runner が使う routes テーブルの操作を持つ

### [change.go](../../../runner/src/route/repository/change.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteRepository.Update` | メソッド | Tenant → Route → 向け先の Workload の順にロックして読み、change を適用して保存する |
| `readRoute` | 関数 | 1行を読む |

### [route.go](../../../runner/src/route/repository/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `routeRow` | 構造体 | routes の行のうち、runner が書く列(dev-docs/database.md) |
| `routeRow.TableName` | メソッド | GORM に、この構造体が routes テーブルの行であることを伝える |
| `routeView` | 構造体 | API で返すために読む行 |
| `routeView.route` | メソッド | 読んだ行を model の値に戻す |
| `newRouteRow` | 関数 | model の Route から、書く行を作る |
| `RouteRepository` | 構造体 | runner が使う routes テーブルの操作 |
| `NewRouteRepository` | 関数 | RouteRepository を作る |
| `routeQuery` | 関数 | Route を Tenant の状態つきで読む問い合わせ |
| `RouteRepository.Create` | メソッド | Tenant と向け先の Workload をロックして確かめ、Route を保存する |
| `claimHost` | 関数 | 同じ host の作成を順番にし、他の Tenant が使っていないかを確かめる |
| `routeInsertError` | 関数 | 挿入の失敗を、破った制約から、host か path の重なりのエラーにする |
| `RouteRepository.Get` | メソッド | Route を読む |
| `RouteRepository.List` | メソッド | 条件に合う Route を、作った順に cursor の続きから最大 Limit 件読む |

### [target.go](../../../runner/src/route/repository/target.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `targetView` | 構造体 | 向けられるかの判断に要る、Workload と今の版の列 |
| `shareLock` | 関数 | 読む行を FOR SHARE でロックする指定を付ける |
| `checkRouteTarget` | 関数 | 向け先の Workload を FOR SHARE でロックし、Route を受けられるかを確かめる |

## runner/src/route/service

Route の操作の手順を組み立てる

### [route.go](../../../runner/src/route/service/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteStore` | interface | service が必要とする Route の保存の操作(repository が満たす) |
| `RouteService` | 構造体 | Route の作成、取得、一覧、付け替え、削除の手順を組み立てる |
| `NewRouteService` | 関数 | RouteService を作る |
| `RouteService.Create` | メソッド | Tenant の中に Route を作る |
| `RouteService.Get` | メソッド | Route を返す |
| `RouteService.List` | メソッド | query の条件に合う Route を1ページ分返す |
| `RouteService.Retarget` | メソッド | 向け先を付け替える |
| `RouteService.Delete` | メソッド | Route の削除を受け付ける |

## runner/src/tenant/controller

Tenant の API の入出力を担当する

### [tenant.go](../../../runner/src/tenant/controller/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantService` | interface | controller が必要とする Tenant の手順(service.TenantService が満たす) |
| `TenantController` | 構造体 | Tenant の API(/api/v1/tenants)を担当する |
| `NewTenantController` | 関数 | TenantController を作る |
| `TenantController.Routes` | メソッド | Tenant の API の一覧を返す(すべて PaaS の鍵だけ) |
| `quotaBody` | 構造体 | 上限の JSON |
| `quotaBody.input` | メソッド | 要求の上限を model の入力にする |
| `createTenantRequest` | 構造体 | POST /api/v1/tenants の本文 |
| `updateTenantRequest` | 構造体 | PATCH /api/v1/tenants/{tenant_id} の本文 |
| `tenantQuotaResponse` | 構造体 | 応答の上限(すべての項目を返す) |
| `tenantResponse` | 構造体 | Tenant の応答(runner/docs/openapi.yaml の Tenant) |
| `newTenantResponse` | 関数 | Tenant を応答の形にする |
| `TenantController.create` | メソッド | POST /api/v1/tenants |
| `TenantController.get` | メソッド | GET /api/v1/tenants/{tenant_id} |
| `TenantController.list` | メソッド | GET /api/v1/tenants |
| `TenantController.update` | メソッド | PATCH /api/v1/tenants/{tenant_id} |
| `TenantController.remove` | メソッド | DELETE /api/v1/tenants/{tenant_id} |

## runner/src/tenant/model

Tenant の値と、その中で決まる規則(name、上限、状態の判断)を持つ

### [cursor.go](../../../runner/src/tenant/model/cursor.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantCursor` | 構造体 | Tenant の一覧の続きの位置 |
| `TenantCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodeTenantCursor` | 関数 | Encode した文字列を元に戻す |

### [name.go](../../../runner/src/tenant/model/name.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantName` | 型 | Tenant の表示用の name |
| `NewTenantName` | 関数 | name を確かめて作る |
| `TenantName.String` | メソッド | name の文字列を返す |

### [page.go](../../../runner/src/tenant/model/page.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantPage` | 構造体 | Tenant の一覧の1ページ分 |

### [quota.go](../../../runner/src/tenant/model/quota.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `QuotaInput` | 構造体 | API で受け取った上限 |
| `QuotaInput.IsEmpty` | メソッド | どの項目も送られていないかを返す |
| `QuotaInput.Overlay` | メソッド | base に、送られた項目だけを重ねた上限を返す |

### [tenant.go](../../../runner/src/tenant/model/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantStatus` | 型 | API で返す Tenant の状態 |
| `NewTenantID` | 関数 | 新しい Tenant の ID(UUID v7)を発行する |
| `TenantRecord` | 構造体 | DB の1行と Tenant を行き来するための値 |
| `Tenant` | 構造体 | 利用者の区切り(= namespace) |
| `NewTenant` | 関数 | 受け付けた Tenant を作る |
| `RestoreTenant` | 関数 | DB から読んだ行を Tenant に戻す |
| `Tenant.Record` | メソッド | DB に書くための値を返す |
| `Tenant.ID` | メソッド | Tenant の ID を返す |
| `Tenant.Name` | メソッド | Tenant の表示用の name を返す |
| `Tenant.Quota` | メソッド | Tenant の上限を返す |
| `Tenant.CreatedAt` | メソッド | 作った時刻を返す |
| `Tenant.Reason` | メソッド | 状態の理由を返す |
| `Tenant.Status` | メソッド | API で返す状態を決める(dev-docs/database.md の「状態と削除の列の分け方」) |
| `Tenant.Cursor` | メソッド | この Tenant を最後に返した一覧の続きの位置を返す |
| `TenantChange` | 構造体 | API で受け取った Tenant の変更 |
| `Tenant.Apply` | メソッド | 変更を適用する |
| `Tenant.RequestDelete` | メソッド | 削除を受け付けた印を付ける |

## runner/src/tenant/repository

runner が使う tenants テーブルの操作を持つ

### [tenant.go](../../../runner/src/tenant/repository/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `tenantRow` | 構造体 | tenants の行のうち、runner が書く列(dev-docs/database.md) |
| `tenantRow.TableName` | メソッド | GORM に、この構造体が tenants テーブルの行であることを伝える |
| `tenantView` | 構造体 | API で返すために読む行 |
| `tenantView.record` | メソッド | 読んだ行を model の値に戻す |
| `newTenantRow` | 関数 | model の Tenant から、書く行を作る |
| `TenantRepository` | 構造体 | runner が使う tenants テーブルの操作 |
| `NewTenantRepository` | 関数 | TenantRepository を作る |
| `TenantRepository.Create` | メソッド | Tenant を保存する |
| `TenantRepository.Get` | メソッド | Tenant を読む |
| `readTenant` | 関数 | 1行を読む |
| `TenantRepository.List` | メソッド | 作った順(created_at、id)に、cursor の続きから最大 limit 件を読む |
| `TenantRepository.Update` | メソッド | 1つのトランザクションの中で、行を FOR UPDATE でロックして読み、change を適用して保存する |

## runner/src/tenant/service

Tenant の操作の手順を組み立てる

### [change.go](../../../runner/src/tenant/service/change.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantService.Update` | メソッド | Tenant の name や上限を変える |
| `TenantService.Delete` | メソッド | Tenant の削除を受け付ける |

### [list.go](../../../runner/src/tenant/service/list.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantService.List` | メソッド | Tenant を作った順に、1ページ分返す |

### [tenant.go](../../../runner/src/tenant/service/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantStore` | interface | service が必要とする Tenant の保存の操作(repository が満たす) |
| `TenantService` | 構造体 | Tenant の作成、取得、一覧、変更、削除の手順を組み立てる |
| `NewTenantService` | 関数 | TenantService を作る |
| `TenantService.Create` | メソッド | Tenant を作る |
| `TenantService.Get` | メソッド | Tenant を返す |

## runner/src/usage/controller

使用量の API の入出力を担当する

### [usage.go](../../../runner/src/usage/controller/usage.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `UsageService` | interface | controller が必要とする使用量の手順(service.UsageService が満たす) |
| `UsageController` | 構造体 | 使用量の API を担当する |
| `NewUsageController` | 関数 | UsageController を作る |
| `UsageController.Routes` | メソッド | 使用量の API の一覧を返す |
| `usageResponse` | 構造体 | 使用量の応答(runner/docs/openapi.yaml の Usage) |
| `resourcesResponse` | 構造体 | Instance 1 つに割り当てた量 |
| `pointResponse` | 構造体 | グラフの 1 つの点 |
| `UsageController.read` | メソッド | GET /api/v1/workloads/{workload_id}/usage |
| `queryInputFrom` | 関数 | クエリの since、until、step を読む |

## runner/src/usage/model

使用量の値と、グラフの範囲と間隔の決まりを持つ

### [usage.go](../../../runner/src/usage/model/usage.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Query` | 構造体 | 使用量のグラフの条件 |
| `QueryInput` | 構造体 | 要求に書かれた条件 |
| `NewQuery` | 関数 | 要求の条件を確かめ、省かれたものを補う |
| `Query.aligned` | メソッド | 範囲を枠の境目にそろえ、まだ値のそろわない枠を除いた条件を返す |
| `fittingStep` | 関数 | 点の数が上限に収まる、切りのよい間隔を選ぶ |
| `Point` | 構造体 | グラフの 1 つの点 |
| `Resources` | 構造体 | Instance 1 つに割り当てた量(今の版の Spec の値) |
| `Usage` | 構造体 | 使用量のグラフ |

## runner/src/usage/repository

watcher が書いた使用量のテーブルを読む

### [usage.go](../../../runner/src/usage/repository/usage.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `UsageRepository` | 構造体 | 使用量を読む |
| `NewUsageRepository` | 関数 | UsageRepository を作る |
| `resourcesView` | 構造体 | 今の版の割り当ての行 |
| `pointView` | 構造体 | 間隔ごとにまとめた行 |
| `UsageRepository.Resources` | メソッド | 今の版の割り当てを返す |
| `UsageRepository.Points` | メソッド | 間隔ごとの使用量を古い順に返す |

## runner/src/usage/service

使用量の読み出しの手順を組み立てる

### [usage.go](../../../runner/src/usage/service/usage.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `UsageStore` | interface | 使用量の読み出し(repository が満たす) |
| `UsageService` | 構造体 | 使用量の読み出しの手順を組み立てる |
| `NewUsageService` | 関数 | UsageService を作る |
| `UsageService.Read` | メソッド | Workload の使用量を返す |

## runner/src/volume/controller

Volume の API の入出力を担当する

### [volume.go](../../../runner/src/volume/controller/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VolumeService` | interface | controller が必要とする Volume の手順(service.VolumeService が満たす) |
| `VolumeController` | 構造体 | Volume の API を担当する |
| `NewVolumeController` | 関数 | VolumeController を作る |
| `VolumeController.Routes` | メソッド | Volume の API の一覧を返す(すべて PaaS の鍵だけ) |
| `createVolumeRequest` | 構造体 | Volume の作成の本文 |
| `resizeVolumeRequest` | 構造体 | 容量の変更の本文 |
| `volumeResponse` | 構造体 | Volume の応答(runner/docs/openapi.yaml の Volume) |
| `newVolumeResponse` | 関数 | Volume を応答の形にする |
| `VolumeController.create` | メソッド | POST /api/v1/tenants/{tenant_id}/volumes |
| `VolumeController.get` | メソッド | GET /api/v1/volumes/{volume_id} |
| `VolumeController.list` | メソッド | GET /api/v1/tenants/{tenant_id}/volumes |
| `VolumeController.resize` | メソッド | PATCH /api/v1/volumes/{volume_id} |
| `VolumeController.remove` | メソッド | DELETE /api/v1/volumes/{volume_id} |
| `respondVolume` | 関数 | 手順の結果を、Volume かエラーの応答にする |
| `volumeIDFrom` | 関数 | パスの volume_id を読む |
| `writeVolumeError` | 関数 | Volume に関わるエラーを HTTP の番号とエラーの形にする |

## runner/src/volume/model

Volume の決まり(検証、状態の変更、状態の決め方)を持つ

### [cursor.go](../../../runner/src/volume/model/cursor.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VolumeCursor` | 構造体 | Volume の一覧の続きの位置 |
| `VolumeCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodeVolumeCursor` | 関数 | Encode した文字列を元に戻す |
| `VolumePage` | 構造体 | Volume の一覧の1ページ分 |

### [volume.go](../../../runner/src/volume/model/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VolumeStatus` | 型 | API で返す Volume の状態 |
| `NewVolumeID` | 関数 | 新しい Volume の ID(UUID v7)を発行する |
| `ParseVolumeID` | 関数 | 文字列を Volume の ID として読む |
| `VolumeInput` | 構造体 | API で受け取った Volume の作成の要求 |
| `VolumeRecord` | 構造体 | DB の1行と Volume を行き来するための値 |
| `Volume` | 構造体 | Workload を消しても残る、データの入れ物 |
| `NewVolume` | 関数 | 作成の要求を確かめて、Volume を作る |
| `volumeSize` | 関数 | 容量を確かめる |
| `RestoreVolume` | 関数 | DB から読んだ行を Volume に戻す |
| `Volume.Record` | メソッド | DB に書くための値を返す |
| `Volume.Status` | メソッド | API で返す状態を決める |
| `Volume.Reason` | メソッド | 状態の理由を返す |
| `Volume.Cursor` | メソッド | この Volume を最後に返した一覧の続きの位置を返す |
| `VolumeBudget` | 構造体 | Tenant の Volume の容量の上限と、他の Volume が使っている分 |
| `VolumeBudget.Admit` | メソッド | 容量 sizeGiB の Volume を持てるかを確かめる |
| `Volume.Resize` | メソッド | 容量を増やす |
| `Volume.RequestDelete` | メソッド | 削除を受け付けた印を付ける |

## runner/src/volume/repository

runner が使う volumes テーブルの操作を持つ

### [tenant.go](../../../runner/src/volume/repository/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `tenantView` | 構造体 | Volume の判断に要る、Tenant の列 |
| `readTenant` | 関数 | Tenant を読む |
| `lockTenant` | 関数 | Tenant を FOR UPDATE でロックして読む |

### [volume.go](../../../runner/src/volume/repository/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `volumeRow` | 構造体 | volumes の行のうち、runner が書く列(dev-docs/database.md) |
| `volumeRow.TableName` | メソッド | GORM に、この構造体が volumes テーブルの行であることを伝える |
| `volumeView` | 構造体 | API で返すために読む行 |
| `VolumeRepository` | 構造体 | runner が使う volumes テーブルの操作 |
| `NewVolumeRepository` | 関数 | VolumeRepository を作る |
| `volumeQuery` | 関数 | Volume を Tenant の状態つきで読む問い合わせ |
| `volumeView.volume` | メソッド | 読んだ行を model の値に戻す |
| `newVolumeRow` | 関数 | model の Volume から、書く行を作る |
| `volumeBudget` | 関数 | Tenant の容量の上限と、except 以外の Volume の合計を読む |
| `VolumeRepository.Create` | メソッド | Tenant を FOR UPDATE でロックし、容量の合計の上限を確かめて、Volume を保存する |
| `VolumeRepository.Get` | メソッド | Volume を読む |
| `VolumeRepository.List` | メソッド | Tenant の中の Volume を、作った順に cursor の続きから最大 limit 件読む |
| `VolumeRepository.Update` | メソッド | Tenant → Volume の順にロックして読み、change を適用して保存する |
| `VolumeRepository.lockedRead` | メソッド | Volume を読む |

## runner/src/volume/service

Volume の作成、取得、一覧、容量の変更、削除の手順を組み立てる

### [volume.go](../../../runner/src/volume/service/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VolumeStore` | interface | service が必要とする Volume の保存の操作(repository が満たす) |
| `VolumeService` | 構造体 | Volume の作成、取得、一覧、容量の変更、削除の手順を組み立てる |
| `NewVolumeService` | 関数 | VolumeService を作る |
| `VolumeService.Create` | メソッド | Tenant の中に Volume を作る |
| `VolumeService.Get` | メソッド | Volume を返す |
| `VolumeService.List` | メソッド | Tenant の中の Volume を1ページ分返す |
| `VolumeService.Resize` | メソッド | 容量を増やす |
| `VolumeService.Delete` | メソッド | Volume の削除を受け付ける |

## runner/src/workload/cluster

Workload の機能が使う Kubernetes の操作を持つ

### [instance.go](../../../runner/src/workload/cluster/instance.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `InstanceCluster` | 構造体 | Kubernetes の Pod から Instance を読む |
| `NewInstanceCluster` | 関数 | InstanceCluster を作る |
| `InstanceCluster.List` | メソッド | Workload の Pod を Instance にして、名前の順に返す |
| `observe` | 関数 | Kubernetes の Pod から、状態の判断に使う事実だけを取り出す |
| `translatePhase` | 関数 | Pod の phase を、model の言葉(InstancePhase)にする |
| `parseSpecVersion` | 関数 | Pod のラベルの Spec の版を読む |
| `timePointer` | 関数 | Kubernetes の時刻を UTC の時刻の指す先にする |

## runner/src/workload/controller

Workload、Spec、Instance の API の入出力を担当する

### [deploy.go](../../../runner/src/workload/controller/deploy.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadController.deploy` | メソッド | POST /api/v1/workloads/{workload_id}/specs |

### [instance.go](../../../runner/src/workload/controller/instance.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `InstanceService` | interface | controller が必要とする Instance の手順(service.InstanceService が満たす) |
| `InstanceController` | 構造体 | Instance の API を担当する |
| `NewInstanceController` | 関数 | InstanceController を作る |
| `InstanceController.Routes` | メソッド | Instance の API の一覧を返す |
| `InstanceController.list` | メソッド | GET /api/v1/workloads/{workload_id}/instances |
| `instanceResponse` | 構造体 | Instance の応答(runner/docs/openapi.yaml の Instance) |
| `newInstanceResponse` | 関数 | Instance を応答の形にする |

### [pipeline.go](../../../runner/src/workload/controller/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PipelineService` | interface | controller が必要とするパイプラインの手順(service.PipelineService が満たす) |
| `PipelineController` | 構造体 | パイプラインの API を担当する |
| `NewPipelineController` | 関数 | PipelineController を作る |
| `PipelineController.Routes` | メソッド | パイプラインの API の一覧を返す |
| `workspaceRequest` | 構造体 | 要求の workspace |
| `pipelineStepRequest` | 構造体 | 要求の1つの step |
| `createPipelineRequest` | 構造体 | POST /api/v1/tenants/{tenant_id}/pipelines の本文 |
| `createPipelineRequest.input` | メソッド | 要求を model の入力にする |
| `workspaceResponse` | 構造体 | 応答の workspace |
| `pipelineStepResponse` | 構造体 | 応答の1つの step |
| `pipelineResponse` | 構造体 | パイプラインの応答(runner/docs/openapi.yaml の Pipeline) |
| `timeText` | 関数 | 時刻を応答の形にする |
| `newPipelineResponse` | 関数 | パイプラインを応答の形にする |
| `pipelineIDFrom` | 関数 | パスの pipeline_id を読む |
| `PipelineController.create` | メソッド | POST /api/v1/tenants/{tenant_id}/pipelines |
| `PipelineController.get` | メソッド | GET /api/v1/pipelines/{pipeline_id} |
| `PipelineController.list` | メソッド | GET /api/v1/tenants/{tenant_id}/pipelines |
| `PipelineController.remove` | メソッド | DELETE /api/v1/pipelines/{pipeline_id} |
| `writePipelineError` | 関数 | パイプラインに関わるエラーを HTTP の番号とエラーの形にする |

### [rollback.go](../../../runner/src/workload/controller/rollback.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `rollbackRequest` | 構造体 | POST /api/v1/workloads/{workload_id}/rollback の本文 |
| `WorkloadController.rollback` | メソッド | POST /api/v1/workloads/{workload_id}/rollback |

### [spec.go](../../../runner/src/workload/controller/spec.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadController.getSpec` | メソッド | GET /api/v1/workloads/{workload_id}/specs/{version} |
| `WorkloadController.listSpecs` | メソッド | GET /api/v1/workloads/{workload_id}/specs |

### [spec_body.go](../../../runner/src/workload/controller/spec_body.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `envResponse` | 構造体 | 応答の環境変数 |
| `fileResponse` | 構造体 | 応答のファイル |
| `resourcesResponse` | 構造体 | 応答の資源 |
| `probeResponse` | 構造体 | 応答の1つの確認 |
| `healthCheckResponse` | 構造体 | 応答のヘルスチェック |
| `newProbeResponse` | 関数 | 確認を応答の形にする |
| `specResponse` | 構造体 | Spec の応答(runner/docs/openapi.yaml の Spec) |
| `newSpecResponse` | 関数 | Spec を応答の形にする |

### [workload.go](../../../runner/src/workload/controller/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadService` | interface | controller が必要とする Workload と Spec の手順(service.WorkloadService が満たす) |
| `WorkloadController` | 構造体 | Workload と Spec の API を担当する |
| `NewWorkloadController` | 関数 | WorkloadController を作る |
| `WorkloadController.Routes` | メソッド | Workload と Spec の API の一覧を返す |
| `WorkloadController.create` | メソッド | POST /api/v1/tenants/{tenant_id}/workloads |
| `WorkloadController.get` | メソッド | GET /api/v1/workloads/{workload_id} |
| `WorkloadController.list` | メソッド | GET /api/v1/tenants/{tenant_id}/workloads |
| `WorkloadController.scale` | メソッド | PATCH /api/v1/workloads/{workload_id} |
| `WorkloadController.remove` | メソッド | DELETE /api/v1/workloads/{workload_id} |
| `WorkloadController.restart` | メソッド | POST /api/v1/workloads/{workload_id}/restart |
| `writeWorkloadError` | 関数 | Workload に関わるエラーを HTTP の番号とエラーの形にする |
| `specFields` | 構造体 | Spec の入力の誤りを、応答の details のどの項目の場所として返すかを決める |
| `writeSpecError` | 関数 | writeWorkloadError の本体 |
| `writeRelationConflict` | 関数 | Workload に関わる Route と Volume のために断ったエラーなら、応答を書いて true を返す |

### [workload_body.go](../../../runner/src/workload/controller/workload_body.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `envRequest` | 構造体 | 要求の環境変数 |
| `fileRequest` | 構造体 | 要求のファイル |
| `portBody` | 構造体 | 要求と応答で共通のポート |
| `mountBody` | 構造体 | 要求と応答で共通の mounts の1項目 |
| `resourcesRequest` | 構造体 | 要求の資源 |
| `probeRequest` | 構造体 | 要求の1つの確認 |
| `healthCheckRequest` | 構造体 | 要求のヘルスチェック |
| `healthCheckRequest.input` | メソッド | 要求のヘルスチェックを model の入力にする |
| `probeRequest.input` | メソッド | 要求の確認を model の入力にする |
| `imagePullAuthRequest` | 構造体 | 要求の image_pull_auth |
| `imagePullAuthRequest.input` | メソッド | 要求の認証情報を model の入力にする |
| `specRequest` | 構造体 | 要求の Spec |
| `permissionBody` | 構造体 | api_permissions の1項目 |
| `specRequest.input` | メソッド | 要求の Spec を model の入力にする |
| `createWorkloadRequest` | 構造体 | POST /api/v1/tenants/{tenant_id}/workloads の本文 |
| `scaleWorkloadRequest` | 構造体 | PATCH /api/v1/workloads/{workload_id} の本文 |
| `reasonResponse` | 構造体 | 応答の理由 |
| `workloadResponse` | 構造体 | Workload の応答(runner/docs/openapi.yaml の Workload) |
| `newWorkloadResponse` | 関数 | Workload を応答の形にする |

## runner/src/workload/model

Workload(Spec、Instance を含む)の値と規則を持つ

### [count.go](../../../runner/src/workload/model/count.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Count` | 型 | Workload の台数 |
| `NewCount` | 関数 | 台数を確かめて作る |
| `countProblem` | 関数 | 台数の決まりを破っている理由を返す |
| `Count.Int` | メソッド | 台数を int で返す |

### [deploy.go](../../../runner/src/workload/model/deploy.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `DeployState` | 構造体 | デプロイの判断に要る、ロックした後の今の状態 |
| `DeployChange` | 構造体 | デプロイで書く内容 |
| `DeployState.NextVersion` | メソッド | 新しい版の番号を返す(一番大きい版 + 1) |
| `Workload.Deploy` | メソッド | 公開した Spec の版に切り替える |
| `Workload.Rollback` | メソッド | 指定した版に切り替える |
| `Workload.switchSpec` | メソッド | 動かす版を切り替える |

### [env.go](../../../runner/src/workload/model/env.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `EnvInput` | 構造体 | API で受け取った環境変数 |
| `EnvVar` | 構造体 | コンテナに渡す環境変数 |
| `EnvVar.Name` | メソッド | 環境変数の名前を返す |
| `EnvVar.IsSecret` | メソッド | 秘密の値かを返す |
| `EnvVar.PlainValue` | メソッド | 秘密でない環境変数の値を返す |
| `EnvVar.Secret` | メソッド | 秘密の値を返す |
| `envNameProblem` | 関数 | 環境変数の名前の決まりを破っている理由を返す |
| `isEnvNameChar` | 関数 | 環境変数の名前に使える文字(英字、数字、-、_、.)かを返す |
| `requiredValue` | 関数 | env の value と files の content が送られていて、使える中身かを確かめる |
| `newEnvVars` | 関数 | 環境変数の一覧を確かめて作る |

### [file.go](../../../runner/src/workload/model/file.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `reservedPath` | 関数 | path が置けない場所(の中)にあるとき、その場所を返す |
| `FileInput` | 構造体 | API で受け取ったファイル |
| `File` | 構造体 | コンテナにファイルとしてマウントする中身 |
| `File.Path` | メソッド | コンテナの中の path を返す |
| `File.IsSecret` | メソッド | 秘密の値かを返す |
| `File.PlainContent` | メソッド | 秘密でないファイルの中身を返す |
| `File.Secret` | メソッド | 秘密の中身を返す |
| `filePathProblem` | 関数 | ファイルの path の決まりを破っている理由を返す |
| `hasLongElement` | 関数 | path の / で区切った要素に、255 バイトを超えるものがあるかを返す |
| `newFiles` | 関数 | ファイルの一覧を確かめて作る |
| `findPathConflict` | 関数 | これまでのファイルと path がぶつかる理由を返す |

### [health_check.go](../../../runner/src/workload/model/health_check.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ProbeInput` | 構造体 | API で受け取った1つの確認 |
| `HealthCheckInput` | 構造体 | API で受け取ったヘルスチェック |
| `Probe` | 構造体 | 検証を通った1つの確認 |
| `Probe.Type` | メソッド | 確認の種類(http、tcp、command)を返す |
| `Probe.Port` | メソッド | 確認するポートの name を返す |
| `Probe.Path` | メソッド | http の確認のパスを返す |
| `Probe.Command` | メソッド | command の確認のコマンドを返す |
| `Probe.InitialDelaySeconds` | メソッド | 確かめ始めるまでの猶予の秒数を返す |
| `Probe.PeriodSeconds` | メソッド | 確かめる間隔の秒数を返す |
| `Probe.TimeoutSeconds` | メソッド | 1回の確認を待つ秒数を返す |
| `Probe.FailureThreshold` | メソッド | 続けて何回失敗したら失敗とみなすかを返す |
| `HealthCheck` | 構造体 | Spec のヘルスチェック |
| `HealthCheck.Readiness` | メソッド | 省かれていれば nil を返す(応答でも省いたままにする) |
| `HealthCheck.Liveness` | メソッド | 省かれていれば nil を返す |
| `HealthCheck.IsEmpty` | メソッド | どちらの確認も省かれているかを返す |
| `HealthCheck.Record` | メソッド | DB に書くための値を返す |
| `restoreHealthCheck` | 関数 | DB から読んだ値を HealthCheck に戻す |
| `probeContext` | 構造体 | 確認の検証に要る、同じ Spec の他の項目 |
| `newHealthCheck` | 関数 | ヘルスチェックを確かめて作る |
| `newProbe` | 関数 | 1つの確認を確かめて作る |
| `rejectProbeField` | 関数 | その種類で使わない項目が送られていたら断る(効いていないのに、効いていると思い込まれないため) |
| `pickProbeNumber` | 関数 | 確認の数の項目を確かめる |
| `checkProbePort` | 関数 | http と tcp の確認の port が、同じ Spec の http か tcp のポートの name かを確かめる |
| `checkProbePath` | 関数 | http の確認のパスを確かめる |
| `unsafePathRune` | 関数 | 確認のパスに使えない文字(制御文字、空白、#)かを返す |
| `HealthCheckInput.probeCommands` | メソッド | ヘルスチェックの command の確認のコマンドを、項目の場所つきで返す(command と args に足して数えるため) |
| `sameProbe` | 関数 | 2つの確認が、実際に同じ確認かを返す |
| `sameHealthCheck` | 関数 | 実際に使う確認どうしが同じかを返す |
| `liveness` | 関数 | DB の値から liveness を取り出す |

### [input.go](../../../runner/src/workload/model/input.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `problemList` | 構造体 | Workload の入力の不正を集める入れ物 |
| `problemList.err` | メソッド | 集めた不正から error を作る |

### [instance.go](../../../runner/src/workload/model/instance.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `InstanceState` | 型 | Instance(動いている1つ)の状態 |
| `isFailedWaitingReason` | 関数 | コンテナの待ちの理由が、失敗とみなすものかを返す |
| `Termination` | 構造体 | コンテナが前に終わったときの記録 |
| `InstancePhase` | 型 | Instance の段階 |
| `InstanceObservation` | 構造体 | Kubernetes の Pod から読み取った Instance の事実 |
| `Instance` | 構造体 | 実際に動いている1つ |
| `NewInstance` | 関数 | Pod の事実(InstanceObservation)から Instance を作る |
| `judgeState` | 関数 | Pod の事実から Instance の状態を決める |
| `describeLastError` | 関数 | 失敗とみなす待ちの理由と、一番新しい終了の理由と終了コードを、1つの文にする |

### [mount.go](../../../runner/src/workload/model/mount.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `MountInput` | 構造体 | API で受け取った mounts の1項目 |
| `Mount` | 構造体 | Volume をコンテナのどこに置くか |
| `Mount.Volume` | メソッド | Volume の name を返す |
| `Mount.Path` | メソッド | コンテナの中の path を返す |
| `Mount.ReadOnly` | メソッド | 読み取り専用かを返す |
| `newMounts` | 関数 | mounts を確かめて作る |
| `Spec.Mounts` | メソッド | mounts の一覧を返す |
| `Spec.MountRecords` | メソッド | mounts を DB の形にする |
| `restoreMounts` | 関数 | DB の形を mounts に戻す |
| `sameMounts` | 関数 | 並び順を無視して、同じ mounts かを返す |
| `MountedVolume` | 構造体 | マウントしようとしている Volume の、今の様子 |
| `CheckMounts` | 関数 | mounts を持つ Workload にしてよいかを確かめる |

### [name.go](../../../runner/src/workload/model/name.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Name` | 型 | Workload とポートの name |
| `NewName` | 関数 | name を確かめて作る |
| `Name.String` | メソッド | name の文字列を返す |

### [pipeline.go](../../../runner/src/workload/model/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PipelineStatus` | 型 | API で返すパイプラインの状態 |
| `NewPipelineID` | 関数 | 新しいパイプラインの ID(UUID v7)を発行する |
| `ParsePipelineID` | 関数 | 文字列をパイプラインの ID として読む |
| `PipelineRecord` | 構造体 | DB の1行とパイプラインを行き来するための値 |
| `Pipeline` | 構造体 | job を順番に実行する 1 回分 |
| `NewPipeline` | 関数 | 受け付けたパイプラインと、その step の Workload を作る |
| `RestorePipeline` | 関数 | DB から読んだ行と step を、パイプラインに戻す |
| `Pipeline.Record` | メソッド | DB に書くための値を返す |
| `Pipeline.Steps` | メソッド | 実行順の step の Workload を返す |
| `Pipeline.StepName` | メソッド | step の name(Workload の name から、パイプラインの name を除いたもの)を返す |
| `Pipeline.Status` | メソッド | API で返す状態を決める |
| `Pipeline.Cursor` | メソッド | このパイプラインを最後に返した一覧の続きの位置を返す |
| `Pipeline.RequestDelete` | メソッド | 削除を受け付けた印を付ける |
| `PipelineCursor` | 構造体 | パイプラインの一覧の続きの位置 |
| `PipelineCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodePipelineCursor` | 関数 | Encode した文字列を元に戻す |
| `PipelinePage` | 構造体 | パイプラインの一覧の1ページ分 |

### [pipeline_request.go](../../../runner/src/workload/model/pipeline_request.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PipelineInput` | 構造体 | API で受け取ったパイプラインの作成の要求 |
| `WorkspaceInput` | 構造体 | step の間でファイルを渡す Volume の指定 |
| `PipelineStepInput` | 構造体 | 1つの step |
| `Workspace` | 構造体 | 確かめ終えた workspace の指定 |
| `PipelineRequest` | 構造体 | 確かめ終えたパイプラインの作成の要求 |
| `WorkspaceVolumeName` | 関数 | パイプラインの workspace の Volume の name を返す |
| `NewPipelineRequest` | 関数 | 作成の要求を確かめて作る |
| `newWorkspace` | 関数 | workspace の指定を確かめる |
| `withWorkspace` | 関数 | workspace があれば、step の mounts に足した Spec の入力を返す |
| `newStepSpec` | 関数 | step の Spec を、workspace の mounts を足して job の Spec として確かめる |
| `PipelineRequest.ID` | メソッド | パイプラインの ID を返す |
| `PipelineRequest.Name` | メソッド | パイプラインの name を返す |
| `PipelineRequest.Workspace` | メソッド | workspace の指定を返す |
| `PipelineRequest.Steps` | メソッド | 実行順の step(job の Workload の作成の要求)を返す |

### [port.go](../../../runner/src/workload/model/port.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Protocol` | 型 | ポートの protocol(shared/model と同じもの。reconciler と同じ意味で使う) |
| `PortInput` | 構造体 | API で受け取ったポート |
| `Port` | 構造体 | Workload が受け付けるポート |
| `Port.Name` | メソッド | ポートの name を返す |
| `Port.Number` | メソッド | ポートの番号を返す |
| `Port.Protocol` | メソッド | ポートの protocol を返す |
| `newPorts` | 関数 | ポートの一覧を確かめて作る |
| `newPort` | 関数 | 1つのポートを確かめる |

### [pull_auth.go](../../../runner/src/workload/model/pull_auth.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ImagePullAuthInput` | 構造体 | API で受け取った image_pull_auth |
| `newPullAuth` | 関数 | image_pull_auth を確かめて作る |
| `Spec.PullAuth` | メソッド | イメージを取る認証情報を返す |
| `pullAuthSlot` | 関数 | image_pull_auth の password の暗号文を置く場所 |
| `samePullAuth` | 関数 | 認証情報が同じかを返す |

### [resources.go](../../../runner/src/workload/model/resources.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ResourcesInput` | 構造体 | API で受け取った資源 |
| `Resources` | 構造体 | 1つの Instance に確保する資源 |
| `newResources` | 関数 | 資源を確かめて作る |

### [routed_ports.go](../../../runner/src/workload/model/routed_ports.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `CheckRoutedPorts` | 関数 | これから動かす版の ports に、Route が使っているポート(routed)がすべてあるかを確かめる |

### [spec.go](../../../runner/src/workload/model/spec.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `SpecInput` | 構造体 | API で受け取った Spec |
| `Spec` | 構造体 | 何を動かすかの1つの版 |
| `NewSpec` | 関数 | long_running の Spec を確かめて作る |
| `fieldPath` | 関数 | 項目の場所を作る |
| `newSpec` | 関数 | Spec の各項目を確かめて、不正を list に集める |
| `Spec.addLongRunningFields` | メソッド | long_running だけの項目を確かめて入れ、job の項目が送られていたら断る |
| `newImage` | 関数 | イメージの書き方の、レジストリに問い合わせる前の確認を行う |
| `commandGroup` | 構造体 | コマンドの並びと、その項目の場所 |
| `checkCommand` | 関数 | command と args と、ヘルスチェックの command の確認に、NUL が無いことと、個数と合計の大きさを確かめる |
| `secondsRange` | 構造体 | 秒数の既定値と、許す範囲 |
| `pickSeconds` | 関数 | 秒数(や回数)を確かめる |
| `Spec.contentBytes` | メソッド | env の value と files の content の、UTF-8 のバイト数の合計を返す(秘密の値も暗号化する前の大きさで数える) |
| `Spec.Publish` | メソッド | 版とイメージの digest を決めた Spec を返す |
| `Spec.Version` | メソッド | 版を返す |
| `Spec.Image` | メソッド | 送られたままのイメージ(タグのこともある)を返す |
| `Spec.ImageDigest` | メソッド | digest に固定したイメージを返す |
| `Spec.Command` | メソッド | command を返す |
| `Spec.Args` | メソッド | args を返す |
| `Spec.Env` | メソッド | 環境変数の一覧を返す |
| `Spec.Files` | メソッド | ファイルの一覧を返す |
| `Spec.Ports` | メソッド | ポートの一覧を返す |
| `Spec.HealthCheck` | メソッド | ヘルスチェックを返す |
| `Spec.portRecords` | メソッド | ポートを DB の形で返す(実際に使う readiness を決めるのに使う) |
| `Spec.Resources` | メソッド | 確保する資源を返す |
| `Spec.StopGraceSeconds` | メソッド | 止めるときに待つ秒数を返す |
| `Spec.DeployTimeoutSeconds` | メソッド | 反映を待つ秒数を返す |
| `Spec.CreatedAt` | メソッド | 作った時刻を返す |
| `Spec.APIPermissions` | メソッド | この版の Workload が、実行基盤の API でできることを返す |

### [spec_compare.go](../../../runner/src/workload/model/spec_compare.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Spec.SameContent` | メソッド | 2つの Spec の中身が同じかを返す |
| `Spec.SameNonSecret` | メソッド | 秘密の値の中身を除いて、2つの Spec が同じかを返す(秘密の項目は、名前と secret の印だけを比べる) |
| `Spec.sameWith` | メソッド | SameContent と SameNonSecret の本体 |
| `sameStrings` | 関数 | 順番まで同じかを返す |
| `sameValue` | 関数 | 2つの値が同じかを、一定の時間で比べる |
| `sameEnv` | 関数 | 環境変数の一覧が、並び順を無視して同じかを返す |
| `sameFiles` | 関数 | ファイルの一覧が、並び順を無視して同じかを返す |
| `samePorts` | 関数 | ポートの一覧が、並び順を無視して同じかを返す |

### [spec_job.go](../../../runner/src/workload/model/spec_job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Spec.addJobFields` | メソッド | job だけの項目を確かめて入れ、long_running の項目が送られていたら断る |
| `Spec.Retries` | メソッド | job がやり直す回数を返す |
| `Spec.TimeoutSeconds` | メソッド | job の実行時間の上限を返す |

### [spec_profile.go](../../../runner/src/workload/model/spec_profile.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `newProfile` | 関数 | profile を確かめる |
| `Spec.Profile` | メソッド | Pod の権限の組を返す |

### [spec_record.go](../../../runner/src/workload/model/spec_record.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Sealer` | 型 | 秘密の値を暗号化する関数 |
| `EnvRecord` | 型 | DB の env(jsonb)の1項目 |
| `FileRecord` | 型 | DB の files(jsonb)の1項目 |
| `PortRecord` | 型 | DB の ports(jsonb)の1項目 |
| `SpecRecord` | 構造体 | DB の specs の1行と Spec を行き来するための値 |
| `Spec.Record` | メソッド | DB に書くための値を返す |
| `Opener` | 型 | 秘密の値を復号する関数 |
| `RestoreSpecWithSecrets` | 関数 | DB から読んだ行を、秘密の値を復号して Spec に戻す |
| `RestoreSpec` | 関数 | DB から読んだ行を Spec に戻す |

### [spec_version.go](../../../runner/src/workload/model/spec_version.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `SpecVersion` | 型 | Spec の版の番号 |
| `NewSpecVersion` | 関数 | 指された版の番号を確かめて作る |
| `SpecVersion.Int` | メソッド | 版の番号を int で返す |

### [tenant_room.go](../../../runner/src/workload/model/tenant_room.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantRoom` | 構造体 | Workload を作れるかの判断に要る、Tenant の様子 |
| `TenantRoom.Admit` | メソッド | この Tenant の中に Workload をもう1つ作ってよいかを決める |
| `TenantRoom.AdmitSteps` | メソッド | この Tenant の中に、パイプラインの step を adding 個まとめて作ってよいかを決める |
| `TenantRoom.AdmitWorkspace` | メソッド | sizeGiB の workspace を作ってよいかを決める |

### [workload.go](../../../runner/src/workload/model/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadStatus` | 型 | API で返す Workload の状態 |
| `NewWorkloadID` | 関数 | 新しい Workload の ID(UUID v7)を発行する |
| `Reason` | 構造体 | 状態の理由(Workload の reasons の1項目) |
| `WorkloadRecord` | 構造体 | DB の1行と Workload を行き来するための値 |
| `Workload` | 構造体 | 動かすものの本体 |
| `NewWorkload` | 関数 | 受け付けた Workload を作る |
| `RestoreWorkload` | 関数 | DB から読んだ行を Workload に戻す |
| `Workload.Record` | メソッド | DB に書くための値を返す |
| `Workload.ID` | メソッド | Workload の ID を返す |
| `Workload.TenantID` | メソッド | 属する Tenant の ID を返す |
| `Workload.Name` | メソッド | Workload の name を返す |
| `Workload.Type` | メソッド | Workload の種類を返す |
| `Workload.Count` | メソッド | 台数を返す |
| `Workload.SpecVersion` | メソッド | 今動かすべき Spec の版を返す |
| `Workload.ObservedSpecVersion` | メソッド | 全台への反映が終わった版を返す |
| `Workload.RestartGeneration` | メソッド | 再起動を指示した回数を返す |
| `Workload.Reasons` | メソッド | 状態の理由の一覧を返す |
| `Workload.ReadyCount` | メソッド | 動いている数を返す |
| `Workload.ExitCode` | メソッド | job の終了コードを返す |
| `Workload.Output` | メソッド | job のコンテナが終了メッセージに書いた文字列を返す |
| `Workload.FinishedAt` | メソッド | job が終わった時刻を返す |
| `Workload.CreatedAt` | メソッド | 作った時刻を返す |
| `Workload.awaitingObservation` | メソッド | watcher が status を書いた後で、あるべき状態が変わり、まだ見直していないかを返す |
| `Workload.Status` | メソッド | API で返す状態を決める(dev-docs/database.md の「状態と削除の列の分け方」) |
| `Workload.InternalAddress` | メソッド | クラスタ内のアドレス(&lt;name&gt;.&lt;namespace&gt;.svc.&lt;クラスタのドメイン&gt;)を返す |
| `Workload.Cursor` | メソッド | この Workload を最後に返した一覧の続きの位置を返す |
| `Workload.CheckAcceptsChange` | メソッド | 変えてよい状態かを確かめる |
| `Workload.Scale` | メソッド | 台数を変える |
| `Workload.RequestDelete` | メソッド | 削除を受け付けた印を付ける |

### [workload_cursor.go](../../../runner/src/workload/model/workload_cursor.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadCursor` | 構造体 | Workload の一覧の続きの位置 |
| `WorkloadCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodeWorkloadCursor` | 関数 | Encode した文字列を元に戻す |
| `WorkloadPage` | 構造体 | Workload の一覧の1ページ分 |
| `SpecCursor` | 構造体 | Spec の一覧の続きの位置 |
| `SpecCursor.Encode` | メソッド | 中身を見せない文字列にする |
| `DecodeSpecCursor` | 関数 | Encode した文字列を元に戻す |
| `SpecPage` | 構造体 | Spec の一覧の1ページ分 |

### [workload_job.go](../../../runner/src/workload/model/workload_job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Workload.CheckLongRunning` | メソッド | long_running だけの操作ができるかを確かめる |
| `Workload.CheckDeletable` | メソッド | 単独で削除してよいかを確かめる |
| `Workload.CheckAcceptsSpecChange` | メソッド | 台数や版を変えてよいかを確かめる |

### [workload_request.go](../../../runner/src/workload/model/workload_request.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadInput` | 構造体 | API で受け取った Workload の作成の要求 |
| `WorkloadRequest` | 構造体 | 確かめ終えた Workload の作成の要求 |
| `NewWorkloadRequest` | 関数 | 作成の要求を確かめて作る |
| `WorkloadRequest.Type` | メソッド | Workload の種類を返す |
| `WorkloadRequest.Name` | メソッド | Workload の name を返す |
| `WorkloadRequest.Count` | メソッド | 台数を返す |
| `WorkloadRequest.Spec` | メソッド | Spec(まだ版と digest が決まっていない)を返す |

### [workload_restart.go](../../../runner/src/workload/model/workload_restart.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Workload.advance` | メソッド | あるべき状態を変えたので、世代を 1 増やし、時刻を進める |
| `Workload.Restart` | メソッド | 中身を変えずに入れ替える(再起動)ことを受け付ける |

## runner/src/workload/repository

runner が使う DB の操作を持つ

### [mount.go](../../../runner/src/workload/repository/mount.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `mountRow` | 構造体 | spec_mounts の行(runner だけが書く) |
| `mountRow.TableName` | メソッド | GORM に、この構造体が spec_mounts テーブルの行であることを伝える |
| `insertSpec` | 関数 | Spec の行と mounts の行を入れる |
| `readMounts` | 関数 | Spec の版の mounts を path の順に読む |
| `lockedVolumes` | 関数 | mounts が指す Volume の行を FOR UPDATE でロックする(同時に2つの Workload が、同じ専有のVolume を使わないようにするため) |
| `checkMounts` | 関数 | Workload が mounts を持ってよいかを確かめる |

### [pipeline.go](../../../runner/src/workload/repository/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `pipelineView` | 構造体 | API で返すために読む行 |
| `PipelineRepository` | 構造体 | runner が使う pipelines テーブルの操作 |
| `NewPipelineRepository` | 関数 | PipelineRepository を作る |
| `pipelineQuery` | 関数 | パイプラインを Tenant の状態つきで読む問い合わせ |
| `pipelineView.record` | メソッド | 読んだ行を model の値にする |
| `withSteps` | 関数 | 読んだ行に、step の Workload を実行順に付けて、model の値にする |
| `PipelineRepository.Get` | メソッド | パイプラインと step を読む |
| `readPipeline` | 関数 | Get の本体 |
| `PipelineRepository.List` | メソッド | Tenant の中のパイプラインを、作った順に cursor の続きから最大 limit 件読む |

### [pipeline_create.go](../../../runner/src/workload/repository/pipeline_create.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `pipelineRow` | 構造体 | pipelines の行のうち、runner が書く列(dev-docs/database.md) |
| `pipelineRow.TableName` | メソッド | GORM に、この構造体が pipelines テーブルの行であることを伝える |
| `workspaceVolumeRow` | 構造体 | workspace として作る volumes の行 |
| `workspaceVolumeRow.TableName` | メソッド | GORM に、この構造体が volumes テーブルの行であることを伝える |
| `PipelineRepository.Create` | メソッド | 1つのトランザクションの中で、Tenant を FOR UPDATE でロックし、上限と name を確かめてから、パイプライン、workspace の Volume、全部の step の Workload と Spec を保存する |
| `checkPipelineNames` | 関数 | パイプラインの name と、step の Workload の name が空いているかを確かめる |
| `lockUserVolumes` | 関数 | 全部の step の mounts が指す Volume を、まとめて name の順にロックする(step ごとにロックすると、順番がばらつき、他の要求とデッドロックになるため) |
| `insertPipeline` | 関数 | pipelines の行を入れる |
| `insertWorkspace` | 関数 | workspace があれば、容量の上限を確かめて、専有の Volume を作る |

### [pipeline_delete.go](../../../runner/src/workload/repository/pipeline_delete.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PipelineRepository.Delete` | メソッド | 削除を受け付ける |
| `saveDeletion` | 関数 | 削除の受け付けを、パイプラインと、まだ受け付けていない Volume と step に書く |

### [routed_ports.go](../../../runner/src/workload/repository/routed_ports.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `routedPorts` | 関数 | Workload に向いている Route が使っているポートの name を返す |
| `checkRoutedPorts` | 関数 | これから動かす版の ports に、Route が使っているポートがあるかを確かめる |
| `checkDelete` | 関数 | 削除を新しく受け付けるときに、向いている Route が無いかを確かめる |

### [spec.go](../../../runner/src/workload/repository/spec.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ensureWorkload` | 関数 | Workload があることを確かめる |
| `WorkloadRepository.GetSpec` | メソッド | Spec の1つの版を読む |
| `specSize` | 構造体 | Spec の一覧で、1つの版を返すと応答がどれだけ大きくなるかを表す |
| `WorkloadRepository.ListSpecs` | メソッド | 版の新しい順に、cursor の次から読む |
| `chooseSpecVersions` | 関数 | 新しい順の大きさの並びから、返す版を決める |

### [spec_row.go](../../../runner/src/workload/repository/spec_row.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `specRow` | 構造体 | specs の行のうち、runner が書く列(dev-docs/database.md) |
| `specRow.TableName` | メソッド | GORM に、この構造体が specs テーブルの行であることを伝える |
| `marshalOptional` | 関数 | 省かれた値(nil)は NULL のまま、あれば JSON にする |
| `newSpecRow` | 関数 | model の SpecRecord から、書く行を作る |
| `specRow.record` | メソッド | 読んだ行を model の値に戻す |

### [workload.go](../../../runner/src/workload/repository/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadRepository` | 構造体 | runner が使う workloads と specs テーブルの操作 |
| `NewWorkloadRepository` | 関数 | WorkloadRepository を作る |
| `lockTenant` | 関数 | Tenant の行をロックして、Workload を作れるかの判断に要る列だけを読む |
| `WorkloadRepository.CheckTenant` | メソッド | Tenant が Workload の作成を受け付ける状態かを、ロックせずに確かめる(保存のときに、ロックして確かめ直す) |
| `WorkloadRepository.Create` | メソッド | 1つのトランザクションの中で、Tenant をロックし、Workload の数を数えて上限を確かめ、Workload と Spec(v1)を保存する |
| `countWorkloads` | 関数 | Workload の数の上限に数える Workload の数を返す |
| `translateInsertError` | 関数 | workloads への挿入の失敗を変える |
| `workloadQuery` | 関数 | Workload を読む問い合わせ |
| `WorkloadRepository.Get` | メソッド | Workload を読む |
| `restoreWorkload` | 関数 | 読んだ行と、読んだときのエラーから、Workload か適切なエラーを返す |
| `WorkloadRepository.List` | メソッド | Tenant の中の Workload を、作った順(created_at、id)に、cursor の続きから最大 limit 件読む |

### [workload_change.go](../../../runner/src/workload/repository/workload_change.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `lockWorkload` | 関数 | Tenant を FOR SHARE、Workload を FOR UPDATE でロックしてから、Workload を読む |
| `runnerWriteColumns` | 関数 | runner が変える列を返す |
| `saveWorkload` | 関数 | 変えた Workload を書く |
| `WorkloadRepository.Update` | メソッド | 1つのトランザクションの中で、Tenant と Workload の行をロックして読み、change を適用して保存する |
| `checkScale` | 関数 | 台数を 2 以上に変えるときに、今の版が専有の Volume を使っていないかを確かめる |
| `readSpecRecord` | 関数 | Spec の1つの版の行を読む |
| `WorkloadRepository.Deploy` | メソッド | ロックした Workload の今の版と一番大きい版を読んで plan に渡し、返された変更を、1つのトランザクションで保存する |
| `specRowMissing` | 関数 | 今の版の Spec の行が無いこと(外部キーがあるので起きないはずの不整合)を、内部のエラーとして返す |

### [workload_rollback.go](../../../runner/src/workload/repository/workload_rollback.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadRepository.Rollback` | メソッド | Update と同じロックの下で、指定した版の Spec の行を読んで change に渡し、変わったときだけ保存する |

### [workload_row.go](../../../runner/src/workload/repository/workload_row.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `workloadRow` | 構造体 | workloads の行のうち、runner が書く列(dev-docs/database.md) |
| `workloadRow.TableName` | メソッド | GORM に、この構造体が workloads テーブルの行であることを伝える |
| `workloadView` | 構造体 | API で返すために読む行 |
| `workloadView.record` | メソッド | 読んだ行を model の値に戻す |
| `newWorkloadRow` | 関数 | model の Workload から、書く行を作る |

## runner/src/workload/service

Workload の手順を組み立てる

### [deploy.go](../../../runner/src/workload/service/deploy.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadService.Deploy` | メソッド | Workload の中身を新しい Spec に差し替える(デプロイ) |
| `WorkloadService.planDeploy` | メソッド | ロックした後の今の状態から、デプロイで書く内容を決める |
| `WorkloadService.sameAsCurrent` | メソッド | 新しい Spec が、今の版と同じ中身かを返す |

### [image.go](../../../runner/src/workload/service/image.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `resolveImage` | 関数 | イメージを digest に固定する |

### [instance.go](../../../runner/src/workload/service/instance.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `InstanceReader` | interface | Kubernetes から Instance を読む操作(cluster が満たす) |
| `InstanceService` | 構造体 | Instance の一覧の手順を組み立てる |
| `WorkloadFinder` | interface | Instance を読む前に Workload があるかを確かめる操作(WorkloadStore の一部) |
| `NewInstanceService` | 関数 | InstanceService を作る |
| `InstanceService.List` | メソッド | Workload の Instance を返す |

### [pipeline.go](../../../runner/src/workload/service/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PipelineStore` | interface | service が必要とするパイプラインの保存の操作(repository が満たす) |
| `PipelineService` | 構造体 | パイプラインの作成、取得、一覧、削除の手順を組み立てる |
| `PipelineDependencies` | 構造体 | PipelineService が使う部品 |
| `NewPipelineService` | 関数 | PipelineService を作る |
| `PipelineService.Create` | メソッド | 全部の step を確かめてから、パイプラインを作る |
| `PipelineService.resolveSteps` | メソッド | 全部の step のイメージを digest に固定する |
| `PipelineService.Get` | メソッド | パイプラインを返す |
| `PipelineService.List` | メソッド | Tenant の中のパイプラインを作った順に、1ページ分返す |
| `PipelineService.Delete` | メソッド | 削除を受け付ける |

### [rollback.go](../../../runner/src/workload/service/rollback.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadService.Rollback` | メソッド | 動かす版を、これまでの版のどれかに向け直す |

### [spec.go](../../../runner/src/workload/service/spec.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadService.GetSpec` | メソッド | Spec の1つの版を返す |
| `WorkloadService.ListSpecs` | メソッド | Spec を版の新しい順に、1ページ分返す |

### [workload.go](../../../runner/src/workload/service/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadStore` | interface | service が必要とする Workload と Spec の保存の操作(repository が満たす) |
| `TenantChecker` | interface | Workload の作成の前に、Tenant が受け付ける状態かを確かめる操作(repository が満たす) |
| `ImageResolver` | interface | イメージを digest に固定する操作(registry が満たす) |
| `SecretOpener` | interface | 暗号化した秘密の値を復号する操作(shared/secret の Cipher が満たす) |
| `SecretSealer` | interface | 秘密の値を暗号化する操作(shared/secret の Cipher が満たす) |
| `WorkloadService` | 構造体 | Workload と Spec の作成、取得、一覧、台数の変更、デプロイ、巻き戻し、削除の手順を組み立てる |
| `WorkloadDependencies` | 構造体 | WorkloadService が使う部品 |
| `NewWorkloadService` | 関数 | WorkloadService を作る |
| `WorkloadService.Create` | メソッド | Tenant の中に Workload を作る |

### [workload_change.go](../../../runner/src/workload/service/workload_change.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadService.Scale` | メソッド | 台数を変える |
| `WorkloadService.Delete` | メソッド | Workload の削除を受け付ける |
| `WorkloadService.Restart` | メソッド | 中身を変えずに入れ替える(再起動)ことを受け付ける |

### [workload_read.go](../../../runner/src/workload/service/workload_read.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadService.Get` | メソッド | Workload を返す |
| `WorkloadService.List` | メソッド | Tenant の中の Workload を作った順に、1ページ分返す |
