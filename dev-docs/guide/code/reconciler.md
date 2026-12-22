<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->

# reconciler のコード

最終更新: 2026-12-23 06:06 JST

[← コードの索引](README.md)

- [reconciler/src](#reconcilersrc)
- [reconciler/src/cluster](#reconcilersrccluster)
- [reconciler/src/config](#reconcilersrcconfig)
- [reconciler/src/model](#reconcilersrcmodel)
- [reconciler/src/repository](#reconcilersrcrepository)
- [reconciler/src/service](#reconcilersrcservice)

## reconciler/src

reconciler のエントリーポイント

### [healthcheck.go](../../../reconciler/src/healthcheck.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `isHealthcheck` | 関数 | コンテナのヘルスチェック(`reconciler healthcheck`)として起動されたかを返す |
| `withoutTelemetryForHealthcheck` | 関数 | ヘルスチェックのときは、監視のデータを送らない設定にして返す |

### [main.go](../../../reconciler/src/main.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `main` | 関数 | プログラムの開始地点 |
| `isManifestMigration` | 関数 | 作り方の移行(`reconciler migrate-manifests`)として起動されたかを返す |
| `run` | 関数 | 起動処理の本体 |

### [wire.go](../../../reconciler/src/wire.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `application` | 構造体 | 組み立てた部品一式 |
| `wire` | 関数 | 設定から部品を下の層から順に組み立てる |
| `wireWithTelemetry` | 関数 | 監視ができた後の部品を組み立てる |
| `wireWithDatabase` | 関数 | DB に接続した後の部品(クラスタの接続、リーダー、仕事の繰り返し)を組み立てる |
| `newKeyID` | 関数 | Workload の鍵の ID(UUID v7)を発行する |
| `verifyCluster` | 関数 | DB に記録したクラスタと、今つないでいるクラスタが同じかを確かめる |
| `application.lead` | メソッド | リーダーの間の仕事 |
| `application.close` | メソッド | 組み立てた部品が持つ接続を閉じる |

## reconciler/src/cluster

reconciler が使う Kubernetes の操作を持つ

### [api_key.go](../../../reconciler/src/cluster/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `apiKeySecretName` | 関数 | 鍵の Secret の名前 |
| `apiKeyManifest` | 関数 | 鍵の Secret を組み立てる |
| `addAPIAccess` | 関数 | api_permissions のある版の Pod に、鍵と URL の環境変数と、通信を許すラベルを付ける |
| `apiPolicyManifest` | 関数 | ラベルの付いた Pod にだけ、実行基盤の API への通信を許す NetworkPolicy を組み立てる |
| `apiPeers` | 関数 | API の宛先を返す |
| `cidrPeers` | 関数 | アドレスの範囲を、NetworkPolicy の宛先にする |

### [cleanup.go](../../../reconciler/src/cluster/cleanup.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `managedAPI` | 構造体 | 種類ごとの、一覧の読み方と消し方 |
| `asObject` | 関数 | 種類ごとの List の戻り値を、共通の形にそろえる |
| `Client.managedAPIs` | メソッド | 片付けの対象になる種類を返す |
| `Client.ListManaged` | メソッド | 印(managed-by)の付いたものを、全 namespace から読む |
| `Client.DeleteManaged` | メソッド | 読んだときと同じもの(UID)だけを消す |
| `Client.DeleteOldVersion` | メソッド | 古い版の ConfigMap と Secret か、使えなくなった鍵の Secret を消す |
| `Client.deleteConfigNamed` | メソッド | 同じ名前の ConfigMap と Secret を消す |
| `Client.deleteSecret` | メソッド | Secret を消す |

### [client.go](../../../reconciler/src/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | reconciler の Kubernetes クライアント |
| `NewClient` | 関数 | Client を作る(この時点ではまだクラスタと通信しない) |

### [job.go](../../../reconciler/src/cluster/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `jobConfigName` | 関数 | job の ConfigMap と Secret の名前 |
| `jobManifest` | 関数 | job の Workload の Job を組み立てる |
| `Client.ApplyJob` | メソッド | job を実行させる |
| `Client.createJob` | メソッド | 行がまだあることを確かめて、Job を止めた状態で作る |
| `Client.deleteConfig` | メソッド | job の ConfigMap と Secret(API の鍵のものも)を名前で消す |
| `Client.resumeJob` | メソッド | 止めてある Job を動かす |
| `checkJobOwner` | 関数 | Job がこの Workload のもので、消している途中でないことを確かめる |
| `Client.DeleteJob` | メソッド | Job を Foreground で消す |

### [route.go](../../../reconciler/src/cluster/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteClient` | 構造体 | Route を Ingress にする操作 |
| `NewRouteClient` | 関数 | RouteClient を作る |
| `RouteClient.ingressManifest` | メソッド | Route の Ingress を組み立てる |
| `ingressPaths` | 関数 | path の前方一致を、`/` で区切った部分ごとに比べる形で返す |
| `RouteClient.ApplyRoute` | メソッド | Ingress を作るか、違いがあれば置き換える |
| `RouteClient.createIngress` | メソッド | 行がまだあることを確かめて Ingress を作り、作った後でもう一度確かめる |
| `RouteClient.exposedPorts` | メソッド | 向け先の Service が今受けている TCP の番号を返す |
| `Client.routedTo` | メソッド | name の Workload の Service を指している、実行基盤の Ingress が残っているかを返す |
| `mergeIngress` | 関数 | 今の Ingress の spec と、こちらが付けるラベルと注釈を、あるべき姿にしたものと、違いがあったかを返す |
| `withEntries` | 関数 | current の写しに entries を上書きしたものを返す |
| `RouteClient.DeleteRoute` | メソッド | Ingress を消す |

### [tenant.go](../../../reconciler/src/cluster/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `managedObject` | 構造体 | 1種類の Kubernetes のものを「あるべき姿」にそろえる操作 |
| `managedObject.ensure` | メソッド | 無ければ作り、あっても manifest のハッシュが違えば置き換える |
| `withHash` | 関数 | manifest のハッシュを注釈に書いたメタ情報を返す(元の manifest は変えない) |
| `withServing` | 関数 | 古い版のポートを、注釈に書いたメタ情報を返す |
| `mergeMeta` | 関数 | あるべき姿のラベルと注釈を、今あるものに重ねる |
| `ownedBy` | 関数 | ラベルが、実行基盤が作ったこの Tenant のものを示すかを返す |
| `Client.Apply` | メソッド | Tenant の namespace、ResourceQuota、NetworkPolicy を、あるべき姿にそろえる |
| `Client.ensureNamespace` | メソッド | namespace をそろえる |
| `Client.ensureResourceQuota` | メソッド | ResourceQuota をそろえる |
| `Client.ensureNetworkPolicy` | メソッド | NetworkPolicy をそろえる |
| `Client.Delete` | メソッド | Tenant の namespace を消す |

### [tenant_manifest.go](../../../reconciler/src/cluster/tenant_manifest.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `tenantLabels` | 関数 | Tenant のものに付けるラベル(dev-docs/database.md のラベルの表) |
| `namespaceManifest` | 関数 | Tenant の namespace を組み立てる |
| `resourceQuotaManifest` | 関数 | Tenant の上限(ResourceQuota)を組み立てる |
| `networkPolicyManifest` | 関数 | Tenant の通信の制限を組み立てる(dev-docs/concepts.md の「Tenant」) |
| `namespaceByName` | 関数 | 名前で namespace を選ぶ条件を返す |
| `dnsPorts` | 関数 | DNS の問い合わせに使う UDP と TCP のポート |
| `internetPeers` | 関数 | インターネットへの通信の許可を返す |
| `manifestHash` | 関数 | Kubernetes に送る manifest のハッシュを返す(注釈 launchs.org/manifest-hash に書く) |

### [volume.go](../../../reconciler/src/cluster/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VolumeClient` | 構造体 | Volume を PVC にする操作 |
| `NewVolumeClient` | 関数 | VolumeClient を作る |
| `VolumeClient.claimManifest` | メソッド | Volume の PVC を組み立てる |
| `gibibytes` | 関数 | GiB の数を Kubernetes の量にする |
| `VolumeClient.ApplyVolume` | メソッド | PVC を作るか、容量を増やす |
| `VolumeClient.expand` | メソッド | PVC の容量を増やす |
| `checkClaimOwner` | 関数 | PVC がこの Volume のもので、消している途中でないことを確かめる |
| `VolumeClient.DeleteVolume` | メソッド | PVC を消す |

### [workload.go](../../../reconciler/src/cluster/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `deploymentIdentity` | 構造体 | 反映を決めたときに見た Deployment の、作り直しと変更を見分ける値 |
| `identityOf` | 関数 | Deployment の UID と世代を返す |
| `Client.ApplyWorkload` | メソッド | Workload の Deployment、ConfigMap、Secret、Service を、あるべき姿にそろえる |
| `Client.replaceIfWanted` | メソッド | 判断に使った行のままかを、置き換える直前にもう一度確かめてから、Deployment を置き換える |
| `checkOwner` | 関数 | Deployment がこの Workload のもので、消している途中でないことを確かめる |
| `configNeed` | 構造体 | ConfigMap と Secret を作るかの判断に使う、Deployment の様子 |
| `Client.prepareConfig` | メソッド | この回に ConfigMap と Secret を作る必要があれば作り、その失敗で、置き換えを止めるか(blocked)を返す |

### [workload_config.go](../../../reconciler/src/cluster/workload_config.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `configName` | 関数 | 版ごとの ConfigMap と Secret の名前(&lt;name&gt;-v&lt;version&gt;-&lt;持ち主の UID の先頭 8 文字&gt;-&lt;Spec の行のハッシュ 8 文字&gt;) |
| `versionLabels` | 関数 | 版ごとの ConfigMap と Secret に付けるラベル |
| `ownerReference` | 関数 | Deployment を持ち主にする印を返す |
| `configMapManifest` | 関数 | 今の版の、秘密でない env と files の ConfigMap を組み立てる |
| `secretManifest` | 関数 | 今の版の、秘密の env と files の Secret を組み立てる |
| `serviceManifest` | 関数 | ポートのある Workload の Service を組み立てる |
| `servicePorts` | 関数 | 新しい版のポートを、Service のポートにする |
| `serviceWithPorts` | 関数 | Workload の Service を、与えられたポートで組み立てる |

### [workload_create.go](../../../reconciler/src/cluster/workload_create.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.createDeployment` | メソッド | Deployment を replicas 0 で作る |
| `Client.createConfig` | メソッド | 今の版の ConfigMap と Secret を、Deployment を持ち主にして作る |
| `Client.createSecret` | メソッド | Secret を作る |

### [workload_delete.go](../../../reconciler/src/cluster/workload_delete.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.DeleteWorkload` | メソッド | Workload の Deployment を Foreground で消す |

### [workload_drift.go](../../../reconciler/src/cluster/workload_drift.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `deploymentDrift` | 構造体 | 今の Deployment と、あるべき姿の違い |
| `detectDrift` | 関数 | 今の Deployment を、あるべき姿と比べる |
| `labelsContain` | 関数 | 今のラベルに、あるべきラベルがすべて、同じ値であるかを返す(Kubernetes が足したラベルは気にしない) |
| `specDrifted` | 関数 | spec の、あるべき姿との違いを返す |
| `zeroValueDrifted` | 関数 | DeepDerivative が見ない、0 や false や空が正しい項目の違いを返す |
| `podSpecAdded` | 関数 | あるべき姿に無いのに、今の Pod のひな形にある項目(手で足されたもの)を返す |
| `containerAdded` | 関数 | コンテナに、手で足された項目(環境変数、コマンド、ポート、マウント、特権)があるかを返す |
| `pointerDiffers` | 関数 | 2つのポインターの指す値が違うか(片方だけ nil も違い)を返す |
| `actualReplicas` | 関数 | Deployment の replicas の今の値を返す(kubectl scale で変えられていても気づくため) |

### [workload_manifest.go](../../../reconciler/src/cluster/workload_manifest.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `workloadLabels` | 関数 | Workload のものに付けるラベル(dev-docs/database.md のラベルの表) |
| `envKey` | 関数 | env の ConfigMap と Secret のキー |
| `fileKey` | 関数 | files の ConfigMap と Secret のキー |
| `deploymentManifest` | 関数 | Workload の Deployment を組み立てる |
| `contentHash` | 関数 | Deployment の中身(台数を除く)の manifest のハッシュを返す |
| `podSpec` | 関数 | Pod のひな形の中身を組み立てる |
| `container` | 関数 | 利用者のコンテナを組み立てる |
| `portName` | 関数 | 通信の種類(t か u)と番号から作るポートの名前(`t80`、`u53`)を返す |
| `portNameOf` | 関数 | Kubernetes の通信の種類と番号から、ポートの名前を返す(UDP は u、それ以外は t) |
| `transport` | 関数 | 実行基盤のプロトコルを、Kubernetes のものにする |
| `escapeDollars` | 関数 | command と args の $ を $$ にする |
| `envVars` | 関数 | 環境変数を、送られた並び順のまま組み立てる |
| `fileVolumes` | 関数 | files を、subPath で読み取り専用にマウントする設定を返す |

### [workload_mount.go](../../../reconciler/src/cluster/workload_mount.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `keepExclusive` | 関数 | 今の Deployment が Volume を使っているときの置き換えを Recreate にする |
| `persistentVolumes` | 関数 | Volume(PVC)をコンテナにマウントする設定を返す |

### [workload_outdated.go](../../../reconciler/src/cluster/workload_outdated.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.Outdated` | メソッド | 動いている Deployment が、今の作り方(manifest の組み立て方)と違うかを、注釈のハッシュで返す |
| `replacing` | 関数 | Pod の入れ替えが、まだ一度も終わっていないかを返す |
| `Client.RolledOut` | メソッド | 今の作り方のものへの入れ替えが終わったかを返す |
| `Client.currentAndHash` | メソッド | 今の Deployment(無ければ nil)と、今の作り方でのハッシュを返す |

### [workload_probe.go](../../../reconciler/src/cluster/workload_probe.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `probeManifest` | 関数 | 確認(readiness か liveness)を Kubernetes の probe にする |
| `probesDiffer` | 関数 | 今の probe が、あるべき probe と違うかを返す |
| `handlersDiffer` | 関数 | 確かめ方(http、tcp、command のどれか、その中身)が違うかを返す |
| `sameStrings` | 関数 | 2つの文字列の並びが順番まで同じかを返す |

### [workload_replace.go](../../../reconciler/src/cluster/workload_replace.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.replaceDeployment` | メソッド | Deployment を読み直して、あるべき姿に置き換える |
| `rolloutFinished` | 関数 | 入れ替えが終わったかを返す |
| `Client.recordServing` | メソッド | 入れ替えが終わった版のポートを、注釈だけ更新して記録する(spec は変えないので、世代は増えない) |

### [workload_service.go](../../../reconciler/src/cluster/workload_service.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.ensureService` | メソッド | ポートのある Workload の Service を、無ければ作り、違えば置き換える |
| `serviceDrifted` | 関数 | Service の、こちらが決める項目が、あるべき姿と違うかを返す |
| `portDrifted` | 関数 | Service のポートの、こちらが決める項目(と、あってはならない nodePort)が違うかを返す |
| `ptrTrue` | 関数 | *bool が true を指すかを返す |
| `Client.removeService` | メソッド | 入れ替えが終わった後で、ポートの無い版の Workload の Service を消す |

### [workload_service_ports.go](../../../reconciler/src/cluster/workload_service_ports.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `portKey` | 構造体 | Service のポートを、通信の種類と番号で見分ける値(同じ Workload の中で重ならない) |
| `keyOf` | 関数 | Service のポートの portKey を返す |
| `portKey.nameOf` | メソッド | 通信の種類と番号の名前(`t80`、`u53`)を返す |
| `portKey.servicePort` | メソッド | portKey から、名前と targetPort が名前の Service のポートを作る |
| `servingPlan` | 構造体 | この回に Service と Deployment の注釈へ入れる、古い版のポートの決め方 |
| `planServing` | 関数 | Deployment が今の中身(ハッシュ)のままか、置き換わるのかに合わせて、古いポートの扱いを決める |
| `parseServing` | 関数 | 注釈の値(`t80,u53`)を読む |
| `parseServingToken` | 関数 | `t80` や `u53` の1つを読む |
| `formatServing` | 関数 | ポートを、決まった並び(通信の種類、番号の順)の注釈の値にする |
| `templatePorts` | 関数 | 今の Deployment のひな形のコンテナが開けているポートを返す(TCP と UDP だけ) |
| `rolloutPorts` | 関数 | Service に並べるポートを返す |

## reconciler/src/config

環境変数から reconciler の設定を読み込む

### [config.go](../../../reconciler/src/config/config.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Config` | 構造体 | reconciler の設定値をまとめた構造体 |
| `Load` | 関数 | 環境変数を読み込んで Config を返す |
| `loadCleanup` | 関数 | 片付けの間隔と、残す版の数を環境変数から読む |
| `loadNetworkRules` | 関数 | 通信の制限の決まりを環境変数から読む |
| `loadAPIAccess` | 関数 | Workload から実行基盤の API への行き方を環境変数から読む |
| `splitList` | 関数 | カンマ区切りの一覧を読む |
| `getEnv` | 関数 | 環境変数の値を返す |

## reconciler/src/model

reconciler が使うモデルを持つ(反映するべき Tenant の姿と、通信の制限の決まり)

### [api_key.go](../../../reconciler/src/model/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `APIKey` | 構造体 | Workload に渡す、実行基盤の API の鍵 |
| `APIKeyRecord` | 構造体 | DB の workload_api_keys の、使える鍵の1行 |
| `APIAccess` | 構造体 | Workload から実行基盤の API への行き方 |
| `apiPort` | 関数 | API の URL の形を確かめて、ポートを返す |
| `NewClusterAPIAccess` | 関数 | 実行基盤が同じクラスタの中(namespace)にあるときの行き方を作る |
| `NewAPIAccess` | 関数 | 実行基盤がクラスタの外にあるときの行き方を、URL と、通信を許す宛先の範囲を確かめて作る |
| `APIAccess.URL` | メソッド | Workload に渡す API の URL を返す |
| `APIAccess.Port` | メソッド | API のポートを返す |
| `APIAccess.Namespace` | メソッド | 実行基盤が同じクラスタの中にあるときの namespace を返す |
| `APIAccess.CIDRs` | メソッド | API への通信を許す宛先の範囲を返す |

### [cleanup.go](../../../reconciler/src/model/cleanup.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ManagedKind` | 型 | 実行基盤が作る Kubernetes のものの種類 |
| `ManagedObject` | 構造体 | クラスタにある、実行基盤の印の付いたもの |
| `ManagedObject.Identified` | メソッド | ラベルから DB の行をたどれるかを返す |
| `ExistingIDs` | 構造体 | DB にある行の ID |
| `ExistingIDs.Has` | メソッド | そのものの行が DB にあるかを返す |
| `OldVersion` | 構造体 | 片付ける古い版か、使えなくなった鍵 |
| `CleanupCursor` | 構造体 | 一覧をどこまで見たか |
| `CleanupPage` | 構造体 | 片付けるものの一覧の1ページ |
| `OldVersion.Workload` | メソッド | ConfigMap と Secret の名前を組み立てるための、最小の Workload を返す |
| `OldVersion.Key` | メソッド | 片付ける鍵を返す |

### [job.go](../../../reconciler/src/model/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `JobRecord` | 構造体 | DB の job の Workload の1行と、今の版の Spec、所属する Tenant の状態 |
| `JobAction` | 型 | 1つの job に対して、この回に行うこと |
| `JobRecord.Action` | メソッド | この job にこの回に行うことを決める |
| `JobGuards` | 構造体 | job を作る前と、始める直前に、まだ続けてよいかを確かめる関数 |

### [probe.go](../../../reconciler/src/model/probe.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Probe` | 構造体 | 反映する1つの確認(readiness か liveness) |
| `restoreProbes` | 関数 | DB の行から、実際に使う readiness と liveness を決める |
| `restoreProbe` | 関数 | DB の1つの確認を、反映する確認にする |

### [route.go](../../../reconciler/src/model/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Route` | 構造体 | 反映するべき Route と、その向け先 |
| `Route.Namespace` | メソッド | Route がある namespace 名を返す |
| `Route.Action` | メソッド | この Route にこの回に行うことを決める |
| `Route.ServicePort` | メソッド | 向ける先の Service のポートの番号を返す |
| `Route.httpPort` | メソッド | Route が指す name の http のポートの番号を返す |
| `Route.Priority` | メソッド | 複数の Route が当たるときの優先順位(大きい方が勝つ)を返す |

### [spec_fingerprint.go](../../../reconciler/src/model/spec_fingerprint.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `SpecRecord.Fingerprint` | メソッド | 版、作った時刻、env、files(暗号文のまま)の SHA-256 の先頭 8 文字を返す |

### [tenant.go](../../../reconciler/src/model/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Tenant` | 構造体 | DB に書かれた、反映するべき Tenant の姿(runner が受け付けた内容) |
| `Tenant.Namespace` | メソッド | Tenant の namespace 名を返す |
| `NetworkRules` | 構造体 | Tenant の通信の制限の決まり |
| `NewNetworkRules` | 関数 | 通信の制限の決まりを作る |
| `NetworkRules.IngressNamespace` | メソッド | Ingress コントローラーの namespace を返す |
| `NetworkRules.BlockedCIDRs` | メソッド | 塞ぐアドレスの範囲(メタデータを含み、重複を除き、並び順が決まったもの)を返す |
| `NetworkRules.API` | メソッド | 実行基盤の API への行き方を返す |

### [volume.go](../../../reconciler/src/model/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Volume` | 構造体 | 反映するべき Volume |
| `Volume.Namespace` | メソッド | Volume がある namespace 名を返す |
| `Volume.Action` | メソッド | この Volume にこの回に行うことを決める |

### [workload.go](../../../reconciler/src/model/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Opener` | 型 | DB に暗号化して保存した秘密の値を復号する関数 |
| `WorkloadAction` | 型 | 1つの Workload に対して、この回に行うこと |
| `SpecRecord` | 構造体 | DB の specs の1行(反映に要る列だけ) |
| `WorkloadRecord` | 構造体 | DB の workloads の1行と、今の版の Spec、所属する Tenant の状態 |
| `WorkloadRecord.Action` | メソッド | この Workload にこの回に行うことを決める |
| `WorkloadRecord.Ref` | メソッド | 消すときに使う、Workload を指す値を返す |
| `WorkloadRef` | 構造体 | Kubernetes の中の Workload を指す値(消すのに、Spec は要らない) |
| `WorkloadRef.Namespace` | メソッド | Workload がある namespace 名を返す |
| `EnvItem` | 構造体 | 反映する環境変数 |
| `FileItem` | 構造体 | 反映するファイル |
| `Port` | 構造体 | 反映するポート |
| `Spec` | 構造体 | 反映する Spec(秘密の値は復号済み) |
| `Workload` | 構造体 | Kubernetes に反映するべき Workload の姿(秘密の値は復号済み) |
| `Workload.UsesDedicatedVolume` | メソッド | 専有の Volume をマウントしているかを返す |
| `Workload.Namespace` | メソッド | Workload がある namespace 名を返す |
| `Workload.Ref` | メソッド | Workload を指す値を返す |
| `CreateGuard` | 型 | Kubernetes に新しく作る直前と、Deployment を置き換える直前に、まだ続けてよいかを確かめる関数 |
| `WorkloadRecord.Restore` | メソッド | DB の行を、反映する Workload にする |
| `Workload.OpenSecrets` | メソッド | 秘密の項目を復号した Workload を返す(元の Workload は変えない) |

## reconciler/src/repository

reconciler が使う DB の操作を持つ

### [api_key.go](../../../reconciler/src/repository/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `apiKeyRow` | 構造体 | workload_api_keys の行のうち、reconciler が書く列(dev-docs/database.md) |
| `apiKeyRow.TableName` | メソッド | GORM に、この構造体が workload_api_keys テーブルの行であることを伝える |
| `APIKeyRepository` | 構造体 | Workload の鍵の行を読み書きする |
| `NewAPIKeyRepository` | 関数 | APIKeyRepository を作る |
| `APIKeyRepository.Active` | メソッド | その版の使える鍵を返す |
| `APIKeyRepository.Create` | メソッド | 鍵の行を作る |

### [cleanup.go](../../../reconciler/src/repository/cleanup.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `oldVersionView` | 構造体 | 片付ける版か鍵の行 |
| `CleanupRepository` | 構造体 | DB に無いものと、古い版の片付けに使う読み書き |
| `NewCleanupRepository` | 関数 | CleanupRepository を作る |
| `CleanupRepository.ExistingIDs` | メソッド | DB にある行の ID をすべて返す |
| `CleanupRepository.ListOldVersions` | メソッド | 片付けてよい古い版を、after の続きから返す |
| `CleanupRepository.Prunable` | メソッド | 版を、今も片付けてよいかを返す |
| `CleanupRepository.ListRevokedKeys` | メソッド | 使えなくなった鍵を、after の続きから返す |
| `CleanupRepository.list` | メソッド | 問い合わせを決まった件数まで読み、名前の指紋と、続きの位置を付けて返す |
| `oldVersionView.fingerprint` | メソッド | ConfigMap と Secret の名前に入っている、Spec の行の指紋を作る |
| `CleanupRepository.DeleteOldVersion` | メソッド | 片付けた版の行を消す |
| `CleanupRepository.DeleteRevokedKey` | メソッド | 使えなくなった鍵の行を消す |

### [job.go](../../../reconciler/src/repository/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadRepository.ListJobs` | メソッド | すべての job の Workload を、作った順に返す |
| `WorkloadRepository.MarkJobStarted` | メソッド | job の実行を始めることを DB に残す(job_started_at。最初の時刻を残す) |
| `WorkloadRepository.JobWanted` | メソッド | job の行がまだあり、Workload も Tenant も削除を受け付けておらず、結果が記録されていないかを返す |

### [manifest_migration.go](../../../reconciler/src/repository/manifest_migration.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ManifestMigrationRepository` | 構造体 | 作り方の移行の失敗を記録する |
| `NewManifestMigrationRepository` | 関数 | ManifestMigrationRepository を作る |
| `ManifestMigrationRepository.MarkFailed` | メソッド | Workload を、作り方の移行に失敗した degraded にする |

### [route.go](../../../reconciler/src/repository/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `routeView` | 構造体 | reconciler が読む routes の列と、Tenant の状態、向け先の Workload のポート |
| `RouteRepository` | 構造体 | 反映するべき Route を DB から読む |
| `NewRouteRepository` | 関数 | RouteRepository を作る |
| `RouteRepository.query` | メソッド | routes に Tenant を結合した問い合わせ |
| `RouteRepository.List` | メソッド | すべての Route を、向け先の今の版と前の版のポートと一緒に、作った順に返す |
| `decodePorts` | 関数 | specs の ports を読む |
| `RouteRepository.Wanted` | メソッド | Route の行がまだあり、Route も Tenant も削除を受け付けていないかを返す |

### [tenant.go](../../../reconciler/src/repository/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `tenantView` | 構造体 | reconciler が読む tenants の列 |
| `TenantRepository` | 構造体 | 反映するべき Tenant を DB から読む |
| `NewTenantRepository` | 関数 | TenantRepository を作る |
| `TenantRepository.List` | メソッド | DB にあるすべての Tenant を、作った順に返す |

### [volume.go](../../../reconciler/src/repository/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `volumeView` | 構造体 | reconciler が読む volumes の列と Tenant の状態 |
| `VolumeRepository` | 構造体 | 反映するべき Volume を DB から読む |
| `NewVolumeRepository` | 関数 | VolumeRepository を作る |
| `VolumeRepository.query` | メソッド | volumes に Tenant を結合した問い合わせ |
| `VolumeRepository.List` | メソッド | すべての Volume を作った順に返す |
| `VolumeRepository.Wanted` | メソッド | Volume の行がまだあり、Volume も Tenant も削除を受け付けていないかを返す |

### [workload.go](../../../reconciler/src/repository/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `workloadView` | 構造体 | reconciler が読む workloads の列と、結合した tenants と specs の列 |
| `WorkloadRepository` | 構造体 | 反映するべき Workload を DB から読む |
| `NewWorkloadRepository` | 関数 | WorkloadRepository を作る |
| `WorkloadRepository.query` | メソッド | workloads に Tenant と今の版の Spec を結合した問い合わせを、種類を絞って返す |
| `WorkloadRepository.List` | メソッド | すべての long_running の Workload を、作った順に返す |
| `WorkloadRepository.Wanted` | メソッド | Workload の行がまだあり、Workload も Tenant も削除を受け付けておらず、あるべき状態(generation)が、判断に使った行のままかを返す |
| `workloadView.record` | メソッド | 読んだ行を model の値にする |
| `workloadView.hasTypeColumns` | メソッド | 種類ごとの必須の列があるかを返す |
| `intValue` | 関数 | NULL を 0 にする |

## reconciler/src/service

reconciler の手順(DB のあるべき状態を Kubernetes に反映する仕事)を持つ

### [api_key.go](../../../reconciler/src/service/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `APIKeyStore` | interface | Workload の鍵の行を読み書きする(repository が満たす) |
| `APIKeyIssuer` | 構造体 | api_permissions のある版の鍵を用意する |
| `NewAPIKeyIssuer` | 関数 | APIKeyIssuer を作る |
| `APIKeyIssuer.Issue` | メソッド | 今の版の使える鍵を返す |
| `APIKeyIssuer.create` | メソッド | 新しい鍵の行を作り、その版の使える鍵を読み直して返す |
| `SecretSource` | 構造体 | Workload に渡す秘密の値の出どころ(暗号化した値の復号と、実行基盤の API の鍵) |
| `SecretSource.restore` | メソッド | 行を反映する Workload にし、api_permissions のある版なら鍵を付ける |

### [cleanup.go](../../../reconciler/src/service/cleanup.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `CleanupStore` | interface | 片付けに使う DB の読み書き(repository が満たす) |
| `CleanupCluster` | interface | 片付けに使う Kubernetes の操作(cluster が満たす) |
| `CleanupSettings` | 構造体 | 片付けの決まり |
| `CleanupStep` | 構造体 | DB に行の無いものと、古い版の ConfigMap と Secret を片付ける仕事(shared/service の Step) |
| `NewCleanupStep` | 関数 | CleanupStep を作る |
| `CleanupStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `CleanupStep.Run` | メソッド | 間隔が過ぎていれば片付ける |
| `CleanupStep.deleteOrphans` | メソッド | DB に行の無いものを消す |
| `eachPage` | 関数 | cursor の続きから、決まったページ数まで読み、1つずつ片付ける |
| `CleanupStep.deleteRevokedKeys` | メソッド | 使えなくなった鍵の Secret を消してから、行を消す |
| `CleanupStep.deleteOldVersions` | メソッド | 古い版の ConfigMap と Secret を消してから、行を消す |
| `CleanupStep.deleteOldVersion` | メソッド | 1つの古い版を片付ける |

### [job.go](../../../reconciler/src/service/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `JobSource` | interface | job の読み込みと、始めた記録(repository が満たす) |
| `JobCluster` | interface | job を Kubernetes に反映する操作(cluster が満たす) |
| `JobStep` | 構造体 | job を実行させ、終わったものを片付ける仕事(shared/service の Step) |
| `NewJobStep` | 関数 | JobStep を作る |
| `JobStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `JobStep.Run` | メソッド | すべての job を反映する |
| `JobStep.reconcile` | メソッド | 1つの job を反映する |

### [manifest_migration.go](../../../reconciler/src/service/manifest_migration.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `MigrationStore` | interface | 作り方の移行の失敗を記録する(repository が満たす) |
| `MigrationCluster` | interface | 作り方の移行に使う Kubernetes の操作(cluster が満たす) |
| `MigrationSettings` | 構造体 | 作り方の移行の決まり |
| `ManifestMigration` | 構造体 | 作り方(manifest の組み立て方)が変わった Workload を、少しずつ置き換える仕事 |
| `NewManifestMigration` | 関数 | ManifestMigration を作る |
| `ManifestMigration.Run` | メソッド | 作り方の変わった Workload をすべて置き換え、入れ替えが終わるまで待つ |
| `ManifestMigration.migrate` | メソッド | 1つの Workload を、要れば置き換える |
| `ManifestMigration.replace` | メソッド | Workload を置き換え、入れ替えが終わるまで待つ |

### [route.go](../../../reconciler/src/service/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteSource` | interface | 反映するべき Route を読む(repository が満たす) |
| `RouteCluster` | interface | Route を Kubernetes に反映する操作(cluster が満たす) |
| `RouteStep` | 構造体 | Route を反映する仕事(shared/service の Step) |
| `NewRouteStep` | 関数 | RouteStep を作る |
| `RouteStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `RouteStep.Run` | メソッド | すべての Route を反映する |
| `RouteStep.reconcile` | メソッド | 1つの Route を反映する |

### [tenant.go](../../../reconciler/src/service/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantSource` | interface | 反映するべき Tenant を読む(repository が満たす) |
| `TenantCluster` | interface | Tenant を Kubernetes に反映する操作(cluster が満たす) |
| `TenantStep` | 構造体 | Tenant を反映する仕事(shared/service の Step) |
| `NewTenantStep` | 関数 | TenantStep を作る |
| `TenantStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `TenantStep.Run` | メソッド | DB のすべての Tenant を Kubernetes に反映する |
| `TenantStep.reconcile` | メソッド | 1つの Tenant を反映する |

### [tenant_results.go](../../../reconciler/src/service/tenant_results.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantResults` | 構造体 | 同じ回の中で、Tenant の反映が失敗した Tenant を覚える |
| `NewTenantResults` | 関数 | 空の TenantResults を作る |
| `TenantResults.Reset` | メソッド | 前の回の結果を捨てる |
| `TenantResults.Fail` | メソッド | Tenant の反映が失敗したことを覚える |
| `TenantResults.FailAll` | メソッド | Tenant の一覧を読めなかったことを覚える |
| `TenantResults.Failed` | メソッド | この回に、Tenant の反映が済んでいないかを返す |

### [volume.go](../../../reconciler/src/service/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VolumeSource` | interface | 反映するべき Volume を読む(repository が満たす) |
| `VolumeCluster` | interface | Volume を Kubernetes に反映する操作(cluster が満たす) |
| `VolumeStep` | 構造体 | Volume を反映する仕事(shared/service の Step) |
| `NewVolumeStep` | 関数 | VolumeStep を作る |
| `VolumeStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `VolumeStep.Run` | メソッド | すべての Volume を反映する |
| `VolumeStep.reconcile` | メソッド | 1つの Volume を反映する |

### [workload.go](../../../reconciler/src/service/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadSource` | interface | 反映するべき Workload を読む(repository が満たす) |
| `WorkloadCluster` | interface | Workload を Kubernetes に反映する操作(cluster が満たす) |
| `WorkloadStep` | 構造体 | Workload を反映する仕事(shared/service の Step) |
| `NewWorkloadStep` | 関数 | WorkloadStep を作る |
| `WorkloadStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `WorkloadStep.Run` | メソッド | DB のすべての Workload を Kubernetes に反映する |
| `WorkloadStep.reconcile` | メソッド | 1つの Workload を反映する |
