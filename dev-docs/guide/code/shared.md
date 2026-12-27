<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->

# shared のコード

最終更新: 2026-12-27 02:45 JST

[← コードの索引](README.md)

- [shared](#shared)
- [shared/database](#shareddatabase)
- [shared/health](#sharedhealth)
- [shared/httpauth](#sharedhttpauth)
- [shared/httpobserve](#sharedhttpobserve)
- [shared/kube](#sharedkube)
- [shared/model](#sharedmodel)
- [shared/secret](#sharedsecret)
- [shared/service](#sharedservice)
- [shared/telemetry](#sharedtelemetry)

## shared

実行基盤の複数のサービスで使うものをまとめたモジュール

### [doc.go](../../../shared/doc.go)

型と関数は無い(定数、変数、パッケージの説明だけ)。

## shared/database

PostgreSQL への接続と、サービスで共通の DB の処理(リーダーの選出、クラスタの確認)を持つ

### [attributes.go](../../../shared/database/attributes.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `stateAttribute` | 関数 | 接続の状態(idle か used)の属性 |

### [cluster.go](../../../shared/database/cluster.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VerifyCluster` | 関数 | DB に記録したクラスタと、今つないでいるクラスタが同じかを確かめる |
| `ClusterRepository` | 構造体 | DB に記録したクラスタを読む(書くのは migrate だけ。dev-docs/database.md) |
| `NewClusterRepository` | 関数 | ClusterRepository を作る |
| `ClusterRepository.Verify` | メソッド | 記録したクラスタと今のクラスタが同じかを確かめる |

### [database.go](../../../shared/database/database.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `sessionParameters` | 関数 | 接続ごとに PostgreSQL に設定する値 |
| `Option` | 型 | Open の追加の設定 |
| `WithMaxOpenConns` | 関数 | 同時につなぐ接続の数の上限を決める |
| `Open` | 関数 | GORM で PostgreSQL に接続する |
| `addSessionParameters` | 関数 | 接続文字列(URL の形)に、接続ごとの設定を足す |

### [health.go](../../../shared/database/health.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Health` | 構造体 | DB に接続できるかを確かめる(GET /healthz) |
| `NewHealth` | 関数 | Health を作る |
| `Health.Ping` | メソッド | DB に問い合わせて、応答があるかを確かめる |

### [instrument.go](../../../shared/database/instrument.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Instrument` | 関数 | DB への問い合わせを計測する |
| `registerPoolMetrics` | 関数 | コネクションプールの接続の数と、接続を待った回数と時間のメトリクスを登録する |

### [leader.go](../../../shared/database/leader.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `LeaderOptions` | 構造体 | リーダーの選出の間隔を変える(テスト用) |
| `Leader` | 構造体 | PostgreSQL のロック(pg_advisory_lock)で、同じ名前のサービスの中からリーダーを1台だけ選ぶ |
| `NewLeader` | 関数 | リーダーの選出を作る |
| `Leader.Observe` | メソッド | リーダーかどうか(リーダーなら 1、そうでなければ 0)をメトリクスに出す |
| `leaderKey` | 関数 | サービスの名前から pg_advisory_lock の鍵(64 ビットの整数)を作る |
| `Leader.Run` | メソッド | ctx が終わるまで、リーダーになるのを試し続ける |
| `Leader.runOnce` | メソッド | リーダーになるのを1回試し、なれたら、リーダーでなくなるまで work を動かす |
| `Leader.monitor` | メソッド | ロックを持つ接続に、間隔を空けて問い合わせる |
| `discardConn` | 関数 | 接続をプールに戻さずに閉じる |

### [leader_once.go](../../../shared/database/leader_once.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Leader.RunOnce` | メソッド | リーダーになって work を1回だけ動かし、その結果を返す |

## shared/health

コンテナのヘルスチェックの、サービスで共通の部品を持つ

### [http.go](../../../shared/health/http.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `CheckHTTP` | 関数 | 動いている自分自身(待ち受けアドレス addr)の GET /healthz を呼び、200 が返るかを確かめる |

## shared/httpauth

HTTP の認証の、サービスで共通の部品を持つ

### [bearer.go](../../../shared/httpauth/bearer.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `BearerToken` | 関数 | Authorization ヘッダーから鍵を取り出す |

## shared/httpobserve

HTTP の呼び出しの計測(区間、数、応答時間、エラーの数)を持つ

### [observer.go](../../../shared/httpobserve/observer.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Observer` | 構造体 | API の呼び出しを計測する |
| `Option` | 型 | Observer の追加の設定 |
| `WithLongLived` | 関数 | longLived が true を返す呼び出しを、区間と応答時間の対象から外す |
| `NewObserver` | 関数 | Observer を作る |
| `Observer.Wrap` | メソッド | next を計測つきの handler にして返す |
| `apiCall` | 構造体 | 計測する1回の API の呼び出しの結果 |
| `Observer.record` | メソッド | 1回の呼び出しの結果を、区間、メトリクス、ログに残す |
| `normalizeMethod` | 関数 | HTTP のメソッドを、知っているものだけにそろえる |
| `routeOf` | 関数 | 当たったパスのひな形を返す |
| `statusRecorder` | 構造体 | 応答の HTTP の番号を覚えておく |
| `statusRecorder.WriteHeader` | メソッド | 番号を覚えてから、元の ResponseWriter に渡す |
| `statusRecorder.Unwrap` | メソッド | 元の ResponseWriter を返す(http.ResponseController が Flush などを使えるようにするため) |

## shared/kube

Kubernetes への接続を担当する

### [cache.go](../../../shared/kube/cache.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Resource` | 型 | 手元に写しを持つ種類 |
| `objectCache` | 構造体 | watch で受け取った、実行基盤の印の付いたものの写し |
| `Client.StartCache` | メソッド | resources の写しを作り始める |
| `withoutManagedFields` | 関数 | 使わない管理用の情報(どの項目を誰が書いたか)を捨てる |
| `informerOf` | 関数 | 種類ごとの informer を返す |
| `objectCache.ready` | メソッド | 写しを読んでよいとき(ctx に印があり、最初の一覧を読み終わっている)だけ、その種類の写しを返す |
| `copier` | interface | 写しの中のもの |
| `cachedGet` | 関数 | 写しにあればその複製を、無ければ live(API の読み込み)の結果を返す |
| `itemsIn` | 関数 | 写しの中の、namespace のものを返す |
| `listScope` | 構造体 | 一覧を読む種類と namespace |
| `listScope.answerable` | メソッド | 写しで答えられる範囲の一覧かを返す |
| `cachedList` | 関数 | 写しの中の、条件に合うものの複製を返す |
| `readOnlyTransport` | 構造体 | 写しを読んだ判断のまま Kubernetes に書くのを、通信の直前で止める(model.ErrNeedLive) |
| `readOnlyTransport.RoundTrip` | メソッド | 写しを読んでよい context の、読む以外の呼び出しを断る |

### [cached_clientset.go](../../../shared/kube/cached_clientset.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `cachedClientset` | 構造体 | 読む呼び出しの一部を、写しから答える clientset |
| `coreAPI` | 構造体 | CoreV1 の読み込みを写しから答える |
| `cachedClientset.CoreV1` | メソッド | 写しから答える CoreV1 を返す |
| `appsAPI` | 構造体 | AppsV1 の読み込みを写しから答える |
| `cachedClientset.AppsV1` | メソッド | 写しから答える AppsV1 を返す |
| `batchAPI` | 構造体 | BatchV1 の読み込みを写しから答える |
| `cachedClientset.BatchV1` | メソッド | 写しから答える BatchV1 を返す |
| `networkingAPI` | 構造体 | NetworkingV1 の読み込みを写しから答える |
| `cachedClientset.NetworkingV1` | メソッド | 写しから答える NetworkingV1 を返す |
| `cachedNamespaces` | 構造体 | Namespace の読み込みを写しから答える |
| `coreAPI.Namespaces` | メソッド | 写しから答える Namespaces を返す |
| `cachedNamespaces.Get` | メソッド | Namespace を1つ読む |
| `cachedResourceQuotas` | 構造体 | ResourceQuota の読み込みを写しから答える |
| `coreAPI.ResourceQuotas` | メソッド | 写しから答える ResourceQuotas を返す |
| `cachedResourceQuotas.Get` | メソッド | ResourceQuota を1つ読む |
| `cachedServices` | 構造体 | Service の読み込みを写しから答える |
| `coreAPI.Services` | メソッド | 写しから答える Services を返す |
| `cachedServices.Get` | メソッド | Service を1つ読む |
| `cachedPersistentVolumeClaims` | 構造体 | PersistentVolumeClaim の読み込みを写しから答える |
| `coreAPI.PersistentVolumeClaims` | メソッド | 写しから答える PersistentVolumeClaims を返す |
| `cachedPersistentVolumeClaims.Get` | メソッド | PersistentVolumeClaim を1つ読む |
| `cachedPods` | 構造体 | Pod の読み込みを写しから答える |
| `coreAPI.Pods` | メソッド | 写しから答える Pods を返す |
| `cachedPods.Get` | メソッド | Pod を1つ読む |
| `cachedDeployments` | 構造体 | Deployment の読み込みを写しから答える |
| `appsAPI.Deployments` | メソッド | 写しから答える Deployments を返す |
| `cachedDeployments.Get` | メソッド | Deployment を1つ読む |
| `cachedJobs` | 構造体 | Job の読み込みを写しから答える |
| `batchAPI.Jobs` | メソッド | 写しから答える Jobs を返す |
| `cachedJobs.Get` | メソッド | Job を1つ読む |
| `cachedNetworkPolicies` | 構造体 | NetworkPolicy の読み込みを写しから答える |
| `networkingAPI.NetworkPolicies` | メソッド | 写しから答える NetworkPolicies を返す |
| `cachedNetworkPolicies.Get` | メソッド | NetworkPolicy を1つ読む |
| `cachedIngresses` | 構造体 | Ingress の読み込みを写しから答える |
| `networkingAPI.Ingresses` | メソッド | 写しから答える Ingresses を返す |
| `cachedIngresses.Get` | メソッド | Ingress を1つ読む |
| `cachedPods.List` | メソッド | Pod の一覧を読む |
| `cachedIngresses.List` | メソッド | Ingress の一覧を読む |

### [changes.go](../../../shared/kube/changes.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ChangeSink` | interface | 見直すものを受け取る相手(shared/service の Queue) |
| `PodHandler` | interface | Pod の変化を1つずつ受け取る相手 |
| `Client.NotifyChanges` | メソッド | StartCache で写しを作る間、変わったものが実行基盤のどれのものかを、sink にも渡すようにする |
| `Client.HandlePods` | メソッド | StartCache で Pods の写しを作る間、変化を handler にも渡すようにする |
| `objectCache.subscribeAll` | メソッド | 頼まれた相手に、変化の通知を渡し始める |
| `subscribe` | 関数 | informer の通知を受け取り始める |
| `lastSeen` | 関数 | 消えた通知の中身を返す |
| `changeEvents` | 関数 | informer の通知を、見直すものにして sink に渡す |
| `changeOf` | 関数 | ラベルから、実行基盤のどれのものかを返す |
| `podEvents` | 関数 | informer の通知を PodHandler の形にする |

### [client.go](../../../shared/kube/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | Kubernetes クライアント |
| `NewClient` | 関数 | Client を作成する(この時点ではまだクラスタと通信しない) |
| `tuneRateLimit` | 関数 | クライアント側の呼び出し回数の制限を上げる |
| `NewClientFromClientset` | 関数 | 作成済みの clientset から Client を作る |
| `Client.Host` | メソッド | 接続先の API サーバーを返す |
| `Client.Clientset` | メソッド | Kubernetes API クライアントを返す |
| `Client.ClusterUID` | メソッド | クラスタを識別する ID(kube-system の namespace の UID)を返す |

### [node.go](../../../shared/kube/node.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `NodeTLS` | 構造体 | ノードの kubelet に直接つなぐときの、証明書の確かめ方 |
| `NodeReader` | 構造体 | 各ノードの kubelet を直接読む |
| `Client.NewNodeReader` | メソッド | API サーバーと同じ認証情報で、ノードの kubelet を読む NodeReader を作る |
| `refuseRedirect` | 関数 | 転送の指示に従わない |
| `NodeReader.ReadNode` | メソッド | 住所 address のノードの kubelet から、path の応答を読む |

## shared/model

サービスで共有するモデル(DB の行と、それに付く決まり)を持つ

### [api_access.go](../../../shared/model/api_access.go)

型と関数は無い(定数、変数、パッケージの説明だけ)。

### [change.go](../../../shared/model/change.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ChangeKind` | 型 | 変わったものの種類(実行基盤の用語。Kubernetes の種類ではない) |
| `Change` | 構造体 | 「これを見直して」という印 |

### [cluster.go](../../../shared/model/cluster.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Cluster` | 構造体 | DB とクラスタの取り違えを防ぐための記録(cluster テーブルの1行) |
| `Cluster.TableName` | メソッド | GORM に使うテーブル名を教える(既定の複数形 clusters にしないため) |
| `NewCluster` | 関数 | 記録するクラスタを作る |
| `Cluster.Verify` | メソッド | 今つないでいるクラスタが、記録したクラスタと同じかを確かめる |

### [freshness.go](../../../shared/model/freshness.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `cachedKey` | 構造体 | 写しを読んでよい context の印 |
| `ReadsCache` | 関数 | Kubernetes を、手元の写し(watch で受け取ったもの)から読んでよい context かを返す |
| `CachedFirst` | 関数 | まず手元の写しを読んで work を動かし、書く必要があったとき(ErrNeedLive)だけ、API を読んで動かし直す |
| `RequireLive` | 関数 | 書く直前に呼ぶ |

### [health_check.go](../../../shared/model/health_check.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ProbeRecord` | 構造体 | DB の specs.health_check(jsonb)の、1つの確認(readiness か liveness) |
| `HealthCheckRecord` | 構造体 | DB の specs.health_check(jsonb) |
| `EffectiveReadiness` | 関数 | 実際に使う readiness を返す |

### [labels.go](../../../shared/model/labels.go)

型と関数は無い(定数、変数、パッケージの説明だけ)。

### [pipeline.go](../../../shared/model/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PipelineID` | 型 | パイプラインの ID(UUID v7) |
| `PipelineID.String` | メソッド | ID の文字列を返す |

### [profile.go](../../../shared/model/profile.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Profile` | 型 | Spec で選ぶ、Pod の権限の組 |

### [route.go](../../../shared/model/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteID` | 型 | Route の ID(UUID v7) |
| `RouteID.String` | メソッド | ID の文字列を返す |
| `RouteID.ObjectName` | メソッド | Kubernetes 側のものの名前を返す |
| `RouteID.OwnedBy` | メソッド | Kubernetes のものの印が、実行基盤が作った、この Route のものを示すかを返す |

### [shared_key.go](../../../shared/model/shared_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `SharedKey` | 構造体 | 機械どうしの認証に使う、環境変数で1つ渡される鍵(PaaS の鍵、logger の受け取りの鍵) |
| `NewSharedKey` | 関数 | 共有の鍵を作る |
| `SharedKey.Matches` | メソッド | 送られた鍵が同じかを返す |

### [spec_record.go](../../../shared/model/spec_record.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Protocol` | 型 | ポートの protocol |
| `Protocol.Transport` | メソッド | L4 のプロトコル(tcp か udp)を返す |
| `EnvRecord` | 構造体 | DB の specs.env(jsonb)の1項目 |
| `FileRecord` | 構造体 | DB の specs.files(jsonb)の1項目 |
| `PortRecord` | 構造体 | DB の specs.ports(jsonb)の1項目 |
| `PermissionRecord` | 構造体 | DB の api_permissions(jsonb)の1項目 |
| `ImagePullAuthRecord` | 構造体 | DB の specs.image_pull_auth(jsonb) |

### [tenant.go](../../../shared/model/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantID` | 型 | Tenant の ID(UUID v7 の文字列) |
| `TenantID.Namespace` | メソッド | Tenant の Kubernetes の namespace 名(t- + ID)を返す |
| `TenantID.String` | メソッド | ID の文字列を返す |
| `Quota` | 構造体 | Tenant で使える上限 |

### [workload.go](../../../shared/model/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadID` | 型 | Workload の ID(UUID v7 の文字列) |
| `WorkloadID.String` | メソッド | ID の文字列を返す |
| `WorkloadType` | 型 | Workload の種類 |
| `WorkloadID.OwnedBy` | メソッド | Kubernetes のものの印(ラベル)が、実行基盤が作った、この Workload のものを示すかを返す |
| `ReasonOrder` | 関数 | reasons の並び順(大事な順) |
| `VolumeID` | 型 | Volume の ID(UUID v7) |
| `VolumeID.String` | メソッド | ID の文字列を返す |
| `VolumeID.OwnedBy` | メソッド | Kubernetes のものの印が、実行基盤が作った、この Volume のものを示すかを返す |
| `MountRecord` | 構造体 | Spec の mounts の1項目(DB の spec_mounts の1行) |

## shared/secret

秘密の値(env と files の secret: true の項目)を扱う

### [api_token.go](../../../shared/secret/api_token.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Cipher.APIToken` | メソッド | 鍵の ID から、Workload の鍵の文字列 `lk_&lt;鍵の ID&gt;_&lt;32 バイトの base64url&gt;` を作る |
| `deriveTokenKey` | 関数 | 暗号化の鍵から、Workload の鍵を作るための鍵を導く |
| `ParseAPIToken` | 関数 | 送られた文字列から鍵の ID を取り出す |
| `HashAPIToken` | 関数 | DB に持つ、鍵のハッシュを返す |
| `MatchesAPIToken` | 関数 | 鍵が、DB にあるハッシュのものかを、一定の時間で比べる |

### [cipher.go](../../../shared/secret/cipher.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Sealed` | 構造体 | 暗号化した値 |
| `Cipher` | 構造体 | AES-GCM で秘密の値を暗号化と復号する |
| `NewCipher` | 関数 | base64 の鍵から Cipher を作る |
| `Cipher.KeyID` | メソッド | この鍵の ID を返す |
| `Cipher.Seal` | メソッド | 値を、置き場所に結び付けて暗号化する |
| `Cipher.additionalData` | メソッド | 暗号文の認証の対象に入れる値(鍵の ID と置き場所)を返す |
| `Cipher.Open` | メソッド | 暗号文を、置き場所を確かめて復号する |

### [slot.go](../../../shared/secret/slot.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `SlotKind` | 型 | 暗号文を置く場所の種類 |
| `Slot` | 構造体 | 暗号文を置く場所(どの Workload の、どの版の、env か file か image_pull_auth の、どの名前か) |
| `Slot.encode` | メソッド | 場所を、区切り文字の衝突が起きない形(各項目の長さを前に付ける)のバイト列にする |

### [value.go](../../../shared/secret/value.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Value` | 構造体 | 秘密の値を包む型 |
| `NewValue` | 関数 | 文字列を秘密の値として包む |
| `Value.Reveal` | メソッド | 包んだ値を返す |
| `Value.String` | メソッド | fmt の %s と %v で値が出ないようにする |
| `Value.GoString` | メソッド | fmt の %#v で値が出ないようにする |
| `Value.MarshalJSON` | メソッド | JSON にしても値が出ないようにする |
| `Value.MarshalText` | メソッド | テキストとして書き出す先(YAML など)でも値が出ないようにする |
| `Value.LogValue` | メソッド | slog に渡しても値が出ないようにする |
| `Value.UnmarshalJSON` | メソッド | JSON の文字列を秘密の値として読む |

## shared/service

reconciler と watcher が共通で使う、リーダーの間の仕事の繰り返しを持つ

### [loop.go](../../../shared/service/loop.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ClusterIdentifier` | interface | つないでいるクラスタの ID を返す |
| `ClusterVerifier` | interface | DB に記録したクラスタと、今のクラスタが同じかを確かめる |
| `Step` | interface | 1回分の仕事(例: Tenant を反映する、DB に無いものを消す) |
| `ChangeStep` | interface | 変わった1つだけを見直せる Step |
| `Loop` | 構造体 | 決まった間隔で Step を順に動かす |
| `NewLoop` | 関数 | Loop を作る |
| `Loop.Watch` | メソッド | queue に積まれたものを、間隔を待たずに1つずつ見直すようにする |
| `Loop.Instrument` | メソッド | 仕事1回ごとの区間を記録する提供者を設定する |
| `Loop.Run` | メソッド | リーダーになったときに呼ばれ、leaderCtx が終わるまで仕事を繰り返す |
| `Loop.runFor` | メソッド | 変わった1つだけを、見直せる Step に順に渡す |
| `Loop.verifyCluster` | メソッド | DB とクラスタの組み合わせを確かめる |
| `Loop.runSteps` | メソッド | Step を順に1回ずつ動かす |
| `Loop.runStep` | メソッド | 名前が name の仕事 run を1回動かし、1回ごとに区間を作る |

### [queue.go](../../../shared/service/queue.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Queue` | 構造体 | 見直すものを、届いた順に1つずつ渡す |
| `NewQueue` | 関数 | Queue を作る |
| `Queue.Open` | メソッド | 空にして受け取り始める |
| `Queue.Close` | メソッド | 受け取るのをやめて、残りを捨てる |
| `Queue.reset` | メソッド | 中身を空にして、受け取るかどうかを決める |
| `Queue.Add` | メソッド | 見直すものを足す |
| `Queue.Take` | メソッド | 次に見直すものを1つ取り出す |
| `Queue.Ready` | メソッド | 取り出せるものがあるときに合図が届く通路を返す |
| `Queue.signal` | メソッド | 取り出せるものがあることを知らせる |

## shared/telemetry

全サービスの監視(OpenTelemetry のトレース、メトリクス、ログ)の初期化を持つ

### [config.go](../../../shared/telemetry/config.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Config` | 構造体 | 監視の設定 |
| `otlpEndpointVariables` | 関数 | OTLP の送り先を決める OTel の標準の環境変数 |
| `LoadConfig` | 関数 | OTel の標準の環境変数から Config を作る |

### [handler.go](../../../shared/telemetry/handler.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `traceHandler` | 構造体 | 区間(span)の中で出したログに、トレースの ID を足す |
| `traceHandler.Enabled` | メソッド | 中の handler に任せる |
| `traceHandler.Handle` | メソッド | ctx に区間があれば trace_id と span_id を足してから、中の handler に渡す |
| `traceHandler.WithAttrs` | メソッド | 属性を足した handler を返す(足した後も trace_id を付けられるよう、包み直す) |
| `traceHandler.WithGroup` | メソッド | グループを足した handler を返す(包み直す) |

### [resource.go](../../../shared/telemetry/resource.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `instanceIDAttribute` | 関数 | プロセスを区別する ID の属性(OTel の標準の key は service.instance.id) |
| `serviceNameAttribute` | 関数 | サービスの名前の属性(OTel の標準の key は service.name) |

### [telemetry.go](../../../shared/telemetry/telemetry.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Telemetry` | 構造体 | サービス1つ分の監視の部品(トレース、メトリクス、ログの提供者) |
| `Setup` | 関数 | 監視の部品を作る |
| `newInstanceID` | 関数 | このプロセスを区別する ID を作る |
| `Telemetry.OTLPEnabled` | メソッド | OTLP でも送っているか(送り先があるか)を返す |
| `Telemetry.TracerProvider` | メソッド | トレースの提供者を返す |
| `Telemetry.MeterProvider` | メソッド | メトリクスの提供者を返す |
| `Telemetry.Logger` | メソッド | 標準出力の JSON(区間の中なら trace_id 付き)と、送り先があれば OTLP にも出すロガーを返す |
| `Telemetry.Close` | メソッド | 時間の上限(shutdownTimeout)つきで Shutdown する |
| `Telemetry.Shutdown` | メソッド | 溜まったトレース、メトリクス、ログを送り切ってから止める |
