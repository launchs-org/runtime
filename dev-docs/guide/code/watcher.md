<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->

# watcher のコード

最終更新: 2026-12-27 02:45 JST

[← コードの索引](README.md)

- [watcher/src](#watchersrc)
- [watcher/src/api_key/cluster](#watchersrcapi_keycluster)
- [watcher/src/api_key/model](#watchersrcapi_keymodel)
- [watcher/src/api_key/repository](#watchersrcapi_keyrepository)
- [watcher/src/api_key/service](#watchersrcapi_keyservice)
- [watcher/src/base/fixture](#watchersrcbasefixture)
- [watcher/src/base/pod](#watchersrcbasepod)
- [watcher/src/base/rule](#watchersrcbaserule)
- [watcher/src/base/table](#watchersrcbasetable)
- [watcher/src/cluster](#watchersrccluster)
- [watcher/src/config](#watchersrcconfig)
- [watcher/src/history/cluster](#watchersrchistorycluster)
- [watcher/src/history/model](#watchersrchistorymodel)
- [watcher/src/history/repository](#watchersrchistoryrepository)
- [watcher/src/history/service](#watchersrchistoryservice)
- [watcher/src/route/cluster](#watchersrcroutecluster)
- [watcher/src/route/model](#watchersrcroutemodel)
- [watcher/src/route/repository](#watchersrcrouterepository)
- [watcher/src/route/service](#watchersrcrouteservice)
- [watcher/src/tenant/cluster](#watchersrctenantcluster)
- [watcher/src/tenant/model](#watchersrctenantmodel)
- [watcher/src/tenant/repository](#watchersrctenantrepository)
- [watcher/src/tenant/service](#watchersrctenantservice)
- [watcher/src/usage/cluster](#watchersrcusagecluster)
- [watcher/src/usage/model](#watchersrcusagemodel)
- [watcher/src/usage/repository](#watchersrcusagerepository)
- [watcher/src/usage/service](#watchersrcusageservice)
- [watcher/src/volume/cluster](#watchersrcvolumecluster)
- [watcher/src/volume/model](#watchersrcvolumemodel)
- [watcher/src/volume/repository](#watchersrcvolumerepository)
- [watcher/src/volume/service](#watchersrcvolumeservice)
- [watcher/src/workload/cluster](#watchersrcworkloadcluster)
- [watcher/src/workload/model](#watchersrcworkloadmodel)
- [watcher/src/workload/repository](#watchersrcworkloadrepository)
- [watcher/src/workload/service](#watchersrcworkloadservice)

## watcher/src

watcher のエントリーポイント

### [healthcheck.go](../../../watcher/src/healthcheck.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `isHealthcheck` | 関数 | コンテナのヘルスチェック(`watcher healthcheck`)として起動されたかを返す |
| `withoutTelemetryForHealthcheck` | 関数 | ヘルスチェックのときは、監視のデータを送らない設定にして返す |

### [main.go](../../../watcher/src/main.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `main` | 関数 | プログラムの開始地点 |
| `run` | 関数 | 起動処理の本体 |

### [wire.go](../../../watcher/src/wire.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `application` | 構造体 | 組み立てた部品一式 |
| `wire` | 関数 | 設定から部品を下の層から順に組み立てる |
| `wireWithTelemetry` | 関数 | 監視ができた後の部品を組み立てる |
| `wireWithDatabase` | 関数 | DB に接続した後の部品(クラスタの接続、リーダー、仕事の繰り返し)を組み立てる |
| `wireUsage` | 関数 | 使用量の機能を組み立てる |
| `verifyCluster` | 関数 | DB に記録したクラスタと、今つないでいるクラスタが同じかを確かめる |
| `application.run` | メソッド | ctx が終わるまで仕事をする |
| `application.lead` | メソッド | リーダーの間の仕事を並べて動かす |
| `application.close` | メソッド | 組み立てた部品が持つ接続を閉じる |

## watcher/src/api_key/cluster

Workload の鍵 の機能が使う Kubernetes の操作を持つ

### [api_key.go](../../../watcher/src/api_key/cluster/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.VersionRunning` | メソッド | 鍵の版の Pod が残っているかを返す(読むだけ) |

### [client.go](../../../watcher/src/api_key/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | Workload の鍵 の様子を読む Kubernetes クライアント |
| `NewClient` | 関数 | つなぎ済みのクライアントを使う Client を作る |

## watcher/src/api_key/model

Workload の鍵 の値と、状態の判断を持つ

### [api_key.go](../../../watcher/src/api_key/model/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `StaleKey` | 構造体 | 使えるままになっている、今の版ではない版の Workload の鍵 |
| `StaleKey.MadeFor` | メソッド | ラベルの付いた Instance が、この鍵の版のものかを返す(その Instance は、この鍵を使っている) |

## watcher/src/api_key/repository

Workload の鍵 について watcher が読み書きする DB の操作を持つ

### [api_key.go](../../../watcher/src/api_key/repository/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `staleKeyView` | 構造体 | 使えなくする候補の鍵の行 |
| `APIKeyRepository` | 構造体 | Workload の鍵を使えなくする |
| `NewAPIKeyRepository` | 関数 | APIKeyRepository を作る |
| `APIKeyRepository.ListStale` | メソッド | 使えるままになっている、今の版ではない版の鍵を返す |
| `APIKeyRepository.Revoke` | メソッド | 鍵を使えなくする |

## watcher/src/api_key/service

Workload の鍵 の様子を DB に書き戻す手順を持つ

### [api_key.go](../../../watcher/src/api_key/service/api_key.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `APIKeyStore` | interface | Workload の鍵を読み、使えなくする(repository が満たす) |
| `VersionObserver` | interface | ある版の Instance が残っているかを読む(cluster が満たす) |
| `APIKeyStep` | 構造体 | もう動いていない版の鍵を使えなくする仕事(shared/service の Step) |
| `NewAPIKeyStep` | 関数 | APIKeyStep を作る |
| `APIKeyStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `APIKeyStep.Run` | メソッド | 古い版の鍵を1つずつ確かめる |
| `APIKeyStep.revoke` | メソッド | その版の Instance が残っていなければ、鍵を使えなくする |

## watcher/src/base/fixture

watcher の DB のテストの土台(runner が書いたのと同じ形の行)を持つ

### [fixture.go](../../../watcher/src/base/fixture/fixture.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `OpenWithTenant` | 関数 | 使い捨ての DB に接続し、runner が書いたのと同じ形の Tenant の行を1つ入れる |
| `OpenWithWorkloads` | 関数 | Tenant と、runner が書いたのと同じ形の Workload の行(v1 の Spec つき)を入れた DB を返す |
| `InsertRoute` | 関数 | Workload に向いた Route の行(世代 3)を入れる |

## watcher/src/base/pod

Workload の Pod の読み方のうち、2つ以上の機能(Workload、履歴、Workload の鍵)が同じにするものを持つ

### [pod.go](../../../watcher/src/base/pod/pod.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `List` | 関数 | Workload の Pod を読む |
| `LastTransition` | 関数 | Pod の条件が最後に変わった時刻を返す |
| `KilledMeansOOM` | 関数 | 終了コード 137(強制終了)で理由が Error のコンテナを、メモリ不足とみなしてよいかを返す |

## watcher/src/base/rule

watcher のどの機能でも同じ意味で使う、小さな決まりを持つ

### [action.go](../../../watcher/src/base/rule/action.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Action` | 型 | DB の1つの行(Workload、Volume、Route など)に対して、この回に行うこと |

## watcher/src/base/table

watcher の repository どうしで使い回す、DB の小さな部品を持つ

### [only.go](../../../watcher/src/base/table/only.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `OnlyIDs` | 関数 | column が ids のどれかの行だけに絞る |

## watcher/src/cluster

watcher が使う Kubernetes の操作を持つ

### [client.go](../../../watcher/src/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | watcher の Kubernetes クライアント |
| `NewClient` | 関数 | Client を作る(この時点ではまだクラスタと通信しない) |

## watcher/src/config

環境変数から watcher の設定を読み込む

### [config.go](../../../watcher/src/config/config.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Config` | 構造体 | watcher の設定値をまとめた構造体 |
| `Usage` | 構造体 | CPU とメモリの使用量の集め方の設定 |
| `Load` | 関数 | 環境変数を読み込んで Config を返す |
| `loadUsage` | 関数 | 使用量の集め方の設定を読む |
| `getInterval` | 関数 | 環境変数の正の時間を読む |
| `getRetention` | 関数 | 環境変数の、残す日数を読む |
| `getEnv` | 関数 | 環境変数の値を返す |

## watcher/src/history/cluster

Pod の変化から、終わった Instance を集める

### [instance_exit.go](../../../watcher/src/history/cluster/instance_exit.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ExitSink` | interface | 終わった Instance を受け取る相手(service の ExitQueue) |
| `ExitCollector` | 構造体 | watch で受け取った Pod の変化を、終わった Instance に直して sink に渡す(shared/kube の PodHandler) |
| `NewExitCollector` | 関数 | ExitCollector を作る |
| `ExitCollector.PodChanged` | メソッド | Pod が増えたか変わったときに呼ばれる |
| `ExitCollector.PodGone` | メソッド | Pod が消えたときに、最後に見た姿を受け取る |
| `currentExitKnown` | 関数 | 今のコンテナ(前回のものではない)の終わりが、時刻つきで記録されているかを返す |
| `runningSince` | 関数 | 動いていると記録されているコンテナの、始まりの時刻を返す |
| `ExitCollector.add` | メソッド | 終了を1つ渡す |
| `containerExits` | 関数 | Pod に残っている、前回と今のコンテナの終了を返す |
| `exitReason` | 関数 | コンテナが終わった理由を決める |
| `exitWithoutCode` | 関数 | 終了コードが分からない終了を作る |
| `newExit` | 関数 | Pod のラベルから、どの Workload のどの版かを入れた終了を作る |
| `evicted` | 関数 | ノードから追い出されたか、ノードの停止で終わった Pod かを返す |
| `disruption` | 関数 | 基盤の都合で消されることを表す条件を返す(ノードの不調、ノードの入れ替え、優先度の高い Pod への明け渡しなど) |
| `disruptedBefore` | 関数 | finishedAt の終了が、基盤の都合で消されることが決まった後のものかを返す |
| `stoppedBy` | 関数 | finishedAt の終了が、Pod の削除を求められた後のものかを返す |
| `knownTime` | 関数 | 分かっている時刻だけをポインターにする |

## watcher/src/history/model

履歴 の値と、状態の判断を持つ

### [instance_exit.go](../../../watcher/src/history/model/instance_exit.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ExitReason` | 型 | Instance のコンテナが終わった理由 |
| `InstanceExit` | 構造体 | Instance のコンテナが1回終わった記録(instance_exits の1行) |
| `InstanceExitKey` | 構造体 | 同じ終了かを見分ける値 |
| `InstanceExit.Key` | メソッド | 同じ終了かを見分ける値を返す |

## watcher/src/history/repository

履歴 について watcher が読み書きする DB の操作を持つ

### [history.go](../../../watcher/src/history/repository/history.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `HistoryRepository` | 構造体 | 終わった Instance の記録を書き、古い履歴を消す |
| `NewHistoryRepository` | 関数 | HistoryRepository を作る |
| `HistoryRepository.RecordExit` | メソッド | 終わった Instance を1行足す |
| `HistoryRepository.Prune` | メソッド | before より古い履歴と、Workload ごとに新しい方から keep 件に入らない履歴を消す |

## watcher/src/history/service

履歴 の様子を DB に書き戻す手順を持つ

### [exit_queue.go](../../../watcher/src/history/service/exit_queue.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ChangeSink` | interface | 見直すものを受け取る相手(shared/service の Queue) |
| `ExitQueue` | 構造体 | 終わった Instance を、DB に書けるまで持つ |
| `NewExitQueue` | 関数 | ExitQueue を作る |
| `ExitQueue.Add` | メソッド | 終了を1つ足す |
| `ExitQueue.Pending` | メソッド | まだ DB に書いていない終了を、limit 件まで返す |
| `ExitQueue.Done` | メソッド | DB に書けた終了を除く |

### [history_cleanup.go](../../../watcher/src/history/service/history_cleanup.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `HistoryPruner` | interface | 古い履歴を消す(repository が満たす) |
| `HistoryCleanupStep` | 構造体 | 古い履歴を消す仕事(shared/service の Step) |
| `NewHistoryCleanupStep` | 関数 | HistoryCleanupStep を作る |
| `HistoryCleanupStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `HistoryCleanupStep.Run` | メソッド | 間隔が過ぎていれば、古い履歴を消す |

### [instance_exit.go](../../../watcher/src/history/service/instance_exit.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ExitStore` | interface | 終わった Instance の記録を書く(repository が満たす) |
| `ExitSource` | interface | 集めた終了を渡す(cluster が満たす) |
| `InstanceExitStep` | 構造体 | 終わった Instance を DB に書く仕事(shared/service の Step) |
| `NewInstanceExitStep` | 関数 | InstanceExitStep を作る |
| `InstanceExitStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `InstanceExitStep.Run` | メソッド | 集まっている終了を書く |
| `InstanceExitStep.RunFor` | メソッド | 終了が集まったらすぐに書く |

## watcher/src/route/cluster

Route の機能が使う Kubernetes の操作を持つ

### [client.go](../../../watcher/src/route/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | Route の様子を読む Kubernetes クライアント |
| `NewClient` | 関数 | つなぎ済みのクライアントを使う Client を作る |

### [route.go](../../../watcher/src/route/cluster/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.ObserveRoute` | メソッド | Route の Ingress を読んで、様子を返す(読むだけ) |

## watcher/src/route/model

Route の値と、状態の判断を持つ

### [route.go](../../../watcher/src/route/model/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Route` | 構造体 | DB の Route のうち、watcher が判断するのに要るもの |
| `Route.Namespace` | メソッド | Route がある namespace 名を返す |
| `Route.Action` | メソッド | この Route にこの回に行うことを決める |
| `RouteObservation` | 構造体 | Kubernetes にある Route の Ingress の様子 |
| `RouteState` | 構造体 | 判断した Route の状態 |
| `RouteObservation.Judge` | メソッド | Route の状態を判断する |
| `Route.Matches` | メソッド | DB にある状態が、判断した状態と同じかを返す |

## watcher/src/route/repository

Route について watcher が読み書きする DB の操作を持つ

### [route.go](../../../watcher/src/route/repository/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `routeView` | 構造体 | watcher が読む routes の列 |
| `RouteRepository` | 構造体 | Route の状態の読み書き |
| `NewRouteRepository` | 関数 | RouteRepository を作る |
| `RouteRepository.List` | メソッド | すべての Route を作った順に返す |
| `RouteRepository.UpdateState` | メソッド | 判断した状態を1回の更新で書く |
| `RouteRepository.Delete` | メソッド | 消え終わった Route の行を消す |

## watcher/src/route/service

Route の様子を DB に書き戻す手順を持つ

### [route.go](../../../watcher/src/route/service/route.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `RouteStore` | interface | Route の読み書き(repository が満たす) |
| `RouteObserver` | interface | Kubernetes にある Route の Ingress を読む(cluster が満たす) |
| `RouteStep` | 構造体 | Route の状態を DB に書き戻す仕事(shared/service の Step) |
| `NewRouteStep` | 関数 | RouteStep を作る |
| `RouteStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `RouteStep.Run` | メソッド | すべての Route の状態を確かめて書き戻す |
| `RouteStep.RunFor` | メソッド | 変わった1つだけを確かめて書き戻す |
| `RouteStep.observeAll` | メソッド | only のもの(無ければ全部)を1つずつ確かめる |
| `RouteStep.observe` | メソッド | 1つの Route の様子を見て、必要なら DB に書く |

## watcher/src/tenant/cluster

Tenant の機能が使う Kubernetes の操作を持つ

### [client.go](../../../watcher/src/tenant/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | Tenant の様子を読む Kubernetes クライアント |
| `NewClient` | 関数 | つなぎ済みのクライアントを使う Client を作る |

### [tenant.go](../../../watcher/src/tenant/cluster/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.Observe` | メソッド | Tenant の namespace、ResourceQuota、NetworkPolicy があるかを読む(読むだけ) |
| `foundOrNot` | 関数 | 取得のエラーから、「あった」「無かった」「失敗した」を分ける |

## watcher/src/tenant/model

Tenant の値と、状態の判断を持つ

### [tenant.go](../../../watcher/src/tenant/model/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Tenant` | 構造体 | DB に書かれた Tenant のうち、watcher が状態を判断するのに要るもの |
| `Tenant.Namespace` | メソッド | Tenant の namespace 名を返す |
| `TenantState` | 構造体 | Kubernetes を見て判断した Tenant の状態 |
| `Tenant.Matches` | メソッド | DB にある状態が、判断した状態と同じかを返す |
| `TenantObservation` | 構造体 | Kubernetes にある Tenant のものの様子 |
| `TenantObservation.Judge` | メソッド | 様子から状態を判断する |
| `creating` | 関数 | 理由つきの creating の状態を作る |

## watcher/src/tenant/repository

Tenant について watcher が読み書きする DB の操作を持つ

### [tenant.go](../../../watcher/src/tenant/repository/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `tenantView` | 構造体 | watcher が読む tenants の列 |
| `TenantRepository` | 構造体 | Tenant の状態の読み書き |
| `NewTenantRepository` | 関数 | TenantRepository を作る |
| `TenantRepository.List` | メソッド | DB にあるすべての Tenant を作った順に返す |
| `TenantRepository.UpdateStatus` | メソッド | 状態と理由だけを書く |
| `TenantRepository.Delete` | メソッド | 消え終わった Tenant の行を消す |

## watcher/src/tenant/service

Tenant の様子を DB に書き戻す手順を持つ

### [tenant.go](../../../watcher/src/tenant/service/tenant.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `TenantStore` | interface | Tenant の読み書き(repository が満たす) |
| `TenantObserver` | interface | Kubernetes にある Tenant のものの様子を読む(cluster が満たす。読むだけ) |
| `TenantStep` | 構造体 | Tenant の状態を DB に書き戻す仕事(shared/service の Step) |
| `NewTenantStep` | 関数 | TenantStep を作る |
| `TenantStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `TenantStep.Run` | メソッド | すべての Tenant の状態を確かめて書き戻す |
| `TenantStep.RunFor` | メソッド | 変わった1つだけを確かめて書き戻す |
| `TenantStep.observeAll` | メソッド | only のもの(無ければ全部)を1つずつ確かめる |
| `TenantStep.observe` | メソッド | 1つの Tenant の様子を見て、必要なら DB に書く |

## watcher/src/usage/cluster

Kubernetes の各ノードの kubelet から、使用量を読む

### [kubelet.go](../../../watcher/src/usage/cluster/kubelet.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `NodeReader` | interface | 住所で指したノードの kubelet の応答を読む(shared/kube の NodeReader が満たす) |
| `Kubelet` | 構造体 | kubelet から使用量を読む(service の UsageSource) |
| `NewKubelet` | 関数 | Kubelet を作る |
| `Kubelet.ReadUsage` | メソッド | Instance のいるノードを並べて読む |
| `Kubelet.instances` | メソッド | 動いている Instance を、ノードの住所ごとに、Pod の UID から引けるようにして返す |
| `Kubelet.readNode` | メソッド | 1 つのノードを読み、owners にある Instance の値だけを返す |

### [summary.go](../../../watcher/src/usage/cluster/summary.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `summary` | 構造体 | kubelet の /stats/summary の応答のうち、使う所だけ |
| `podStats` | 構造体 | Pod 1 つ分の値 |
| `containerStats` | 構造体 | コンテナ 1 つ分の値 |
| `networkStats` | 構造体 | Pod の既定のネットワークの累計 |
| `podStats.reading` | メソッド | Pod の値を、実行基盤の言葉に直す |

## watcher/src/usage/model

使用量の読み取りの値と、2 回の読み取りから使用量を出す計算を持つ

### [usage.go](../../../watcher/src/usage/model/usage.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Counters` | 構造体 | 始まってからの累計の通信量 |
| `Reading` | 構造体 | ある Instance を 1 回読んだ値 |
| `Key` | 構造体 | 同じ Instance の読み取りを見分ける値 |
| `Reading.Key` | メソッド | どの Instance の読み取りかを返す |
| `Sample` | 構造体 | 2 回の読み取りの間の使用量 |
| `Reading.Since` | メソッド | 前の読み取り before からの使用量を返す |
| `Reading.Stale` | メソッド | この読み取りが古く、次の読み取りと比べる意味が無くなったかを返す |

## watcher/src/usage/repository

使用量のテーブルへの書き込みを持つ

### [usage.go](../../../watcher/src/usage/repository/usage.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `UsageRepository` | 構造体 | 使用量を書き、まとめ、古いものを消す |
| `NewUsageRepository` | 関数 | UsageRepository を作る |
| `sampleRecord` | 構造体 | DB に渡す 1 行 |
| `UsageRepository.InsertSamples` | メソッド | 使用量をまとめて書く |
| `UsageRepository.Compact` | メソッド | from 以上 until 未満のそのままの値を、1 分ごとにまとめる |
| `UsageRepository.Prune` | メソッド | samplesBefore より古いそのままの値と、minutesBefore より古いまとめを消す |

## watcher/src/usage/service

使用量を集めて書く手順と、まとめて片付ける手順を持つ

### [collect.go](../../../watcher/src/usage/service/collect.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `UsageSource` | interface | 動いているすべての Instance の、今の使用量を読む |
| `SampleStore` | interface | 使用量を書く(repository が満たす) |
| `CollectStep` | 構造体 | 使用量を集めて書く仕事(shared/service の Step) |
| `NewCollectStep` | 関数 | CollectStep を作る |
| `CollectStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `CollectStep.Run` | メソッド | 1 回読み、前の読み取りから値が新しくなった Instance の使用量を書く |
| `CollectStep.forget` | メソッド | いなくなった Instance の読み取りを捨てる |

### [compact.go](../../../watcher/src/usage/service/compact.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `UsageCompactor` | interface | 使用量をまとめて、古いものを消す(repository が満たす) |
| `CompactStep` | 構造体 | 使用量を 1 分ごとにまとめ、古いものを消す仕事(shared/service の Step) |
| `NewCompactStep` | 関数 | CompactStep を作る |
| `CompactStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `CompactStep.Run` | メソッド | 間隔が過ぎていれば、終わった分をまとめ、古いものを消す |

## watcher/src/volume/cluster

Volume の機能が使う Kubernetes の操作を持つ

### [client.go](../../../watcher/src/volume/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | Volume の様子を読む Kubernetes クライアント |
| `NewClient` | 関数 | つなぎ済みのクライアントを使う Client を作る |

### [volume.go](../../../watcher/src/volume/cluster/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.ObserveVolume` | メソッド | Volume の PVC を読んで、様子を返す(読むだけ) |
| `wholeGiB` | 関数 | 量を GiB の整数にする(端数は切り捨てる) |

## watcher/src/volume/model

Volume の値と、状態の判断を持つ

### [volume.go](../../../watcher/src/volume/model/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Volume` | 構造体 | DB の Volume のうち、watcher が判断するのに要るもの |
| `Volume.Namespace` | メソッド | Volume がある namespace 名を返す |
| `Volume.Action` | メソッド | この Volume にこの回に行うことを決める |
| `VolumeObservation` | 構造体 | Kubernetes にある Volume の PVC の様子 |
| `VolumeState` | 構造体 | 判断した Volume の状態 |
| `VolumeObservation.Judge` | メソッド | Volume の状態を判断する |
| `unusable` | 関数 | 理由のある、使えない状態を返す |
| `Volume.Matches` | メソッド | DB にある状態が、判断した状態と同じかを返す |

## watcher/src/volume/repository

Volume について watcher が読み書きする DB の操作を持つ

### [volume.go](../../../watcher/src/volume/repository/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `volumeView` | 構造体 | watcher が読む volumes の列 |
| `releasedSQL` | 関数 | Volume が、終わったパイプラインの workspace か |
| `VolumeRepository` | 構造体 | Volume の状態の読み書き |
| `NewVolumeRepository` | 関数 | VolumeRepository を作る |
| `VolumeRepository.List` | メソッド | すべての Volume を作った順に返す |
| `VolumeRepository.UpdateState` | メソッド | 判断した状態を1回の更新で書く |
| `VolumeRepository.Delete` | メソッド | 消え終わった Volume の行を消す |

## watcher/src/volume/service

Volume の様子を DB に書き戻す手順を持つ

### [volume.go](../../../watcher/src/volume/service/volume.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `VolumeStore` | interface | Volume の読み書き(repository が満たす) |
| `VolumeObserver` | interface | Kubernetes にある Volume の PVC を読む(cluster が満たす) |
| `VolumeStep` | 構造体 | Volume の状態を DB に書き戻す仕事(shared/service の Step) |
| `NewVolumeStep` | 関数 | VolumeStep を作る |
| `VolumeStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `VolumeStep.Run` | メソッド | すべての Volume の状態を確かめて書き戻す |
| `VolumeStep.RunFor` | メソッド | 変わった1つだけを確かめて書き戻す |
| `VolumeStep.observeAll` | メソッド | only のもの(無ければ全部)を1つずつ確かめる |
| `VolumeStep.observe` | メソッド | 1つの Volume の様子を見て、必要なら DB に書く |

## watcher/src/workload/cluster

Workload(job を含む) の機能が使う Kubernetes の操作を持つ

### [client.go](../../../watcher/src/workload/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | Workload(job を含む) の様子を読む Kubernetes クライアント |
| `NewClient` | 関数 | つなぎ済みのクライアントを使う Client を作る |

### [job.go](../../../watcher/src/workload/cluster/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.ObserveJob` | メソッド | job の Job と Pod を読んで、様子を返す(読むだけ) |
| `jobObservation` | 関数 | Job から、動かしているか、終わったかを取り出す |

### [workload.go](../../../watcher/src/workload/cluster/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.ObserveWorkload` | メソッド | Workload の Deployment と Pod を読んで、様子を返す(読むだけ) |
| `Client.ObserveFailedInstances` | メソッド | 失敗で終わった Pod(追い出されたものなど)を、理由が分かる形で返す(読むだけ) |
| `deploymentObservation` | 関数 | Deployment から、様子の数を取り出す |
| `restartGeneration` | 関数 | 注釈の再起動の回数を返す |
| `deploymentProblem` | 関数 | Deployment の条件から、理由の code を決める |
| `podReady` | 関数 | Pod が通信を受けられる状態で、消えている途中でないかを返す |

### [workload_pod.go](../../../watcher/src/workload/cluster/workload_pod.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `podObservation` | 関数 | Pod から、版、再起動の回数、準備の時刻、問題を取り出す |
| `containerMessage` | 関数 | コンテナが自分で書いた終了メッセージを返す |
| `containerProblems` | 関数 | コンテナの今の待ち(waiting)と、今と前回の終了(terminated)から、問題を取り出す |
| `waitingCode` | 関数 | コンテナが待っている理由(Kubernetes の言葉)を、実行基盤の理由の code にする |

## watcher/src/workload/model

Workload(job を含む) の値と、状態の判断を持つ

### [event.go](../../../watcher/src/workload/model/event.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadEvent` | 構造体 | 状態の履歴の1件(workload_events の1行) |
| `Workload.EventOf` | メソッド | 判断した状態を書くときに、履歴に残す1件を返す |
| `Job.EventOf` | メソッド | job の状態を書くときに、履歴に残す1件を返す |
| `sameVisible` | 関数 | 状態と、使える数が、前と同じかを返す |

### [job.go](../../../watcher/src/workload/model/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Job` | 構造体 | DB に書かれた job の Workload のうち、watcher が判断するのに要るもの |
| `Job.Namespace` | メソッド | Workload がある namespace 名を返す |
| `Job.Action` | メソッド | この job にこの回に行うことを決める |
| `JobObservation` | 構造体 | Kubernetes にある job のものの様子 |
| `JobState` | 構造体 | 判断した job の状態 |
| `JobObservation.Judge` | メソッド | job の状態を判断する |
| `JobObservation.judgeRunning` | メソッド | Job の条件がまだ終わりでないときの判断 |
| `Job.carriedCodes` | メソッド | DB にある理由の code を返す |
| `JobState.finish` | メソッド | 終わった状態にする |
| `JobObservation.problemCodes` | メソッド | Instance に見つかった理由を集める |
| `JobObservation.lastExitCode` | メソッド | 最後に終わった Instance の終了コードを返す |
| `JobObservation.lastOutput` | メソッド | 終了コードが wanted に合う Instance のうち、最後に終わったものの終了メッセージを返す |
| `anyExitCode` | 関数 | どの終了コードも選ぶ |
| `JobObservation.lastExited` | メソッド | 終了コードが wanted に合う Instance のうち、最後に終わったものを返す |
| `Job.Matches` | メソッド | DB にある状態が、判断した状態と同じかを返す |

### [job_output.go](../../../watcher/src/workload/model/job_output.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `jobOutput` | 関数 | コンテナが書いた終了メッセージを、DB に保存できる形にする |

### [judge.go](../../../watcher/src/workload/model/judge.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadObservation.Judge` | メソッド | 様子から Workload の状態を判断する |
| `WorkloadObservation.done` | メソッド | 全台への反映が終わったかを返す(count が 0 なら、止まり終わったか) |
| `WorkloadObservation.stopped` | メソッド | 止まり終わっているかを返す |
| `WorkloadObservation.running` | メソッド | 全台が今の版と再起動の回数で使える状態かを返す |
| `WorkloadObservation.templateMatches` | メソッド | Instance のひな形が、今の版と再起動の回数かを返す |
| `WorkloadObservation.judgeRollout` | メソッド | 反映の途中の判断 |
| `Workload.withCarried` | メソッド | DB にある前の理由を、見つかった理由に足す |
| `WorkloadObservation.justBecameReady` | メソッド | count 台がすべて Ready で、そろってから間もない(続くのを待つ 10 秒と、Deployment の数に出るまでの遅れの間)かを返す |
| `rolloutStart` | 関数 | 反映の途中の、時間を測り始めた時刻を返す |
| `WorkloadObservation.replacing` | メソッド | 本当に入れ替えの途中かを返す(古いひな形の Instance が残っている、または Deployment の controller が最新の世代をまだ見ていない) |
| `WorkloadObservation.judgeSettled` | メソッド | 反映が終わった後の判断 |

### [observation.go](../../../watcher/src/workload/model/observation.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `InstanceProblem` | 構造体 | Instance に見つかった問題 |
| `InstanceObservation` | 構造体 | Kubernetes にある1つの Instance(Pod)の様子 |
| `WorkloadObservation` | 構造体 | Kubernetes にある Workload のものの様子(Deployment と Instance から読んだもの) |

### [pipeline.go](../../../watcher/src/workload/model/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Pipeline` | 構造体 | DB に書かれたパイプラインと、実行順の step のうち、watcher が判断するのに要るもの |
| `StepClose` | 構造体 | 動かさずに(あるいは途中で)終わらせる step と、書く状態 |
| `PipelineResult` | 構造体 | 終わったパイプラインの状態 |
| `PipelineDecision` | 構造体 | この回に書くこと |
| `Pipeline.Action` | メソッド | このパイプラインにこの回に行うことを決める |
| `Job.succeeded` | メソッド | step が成功して終わったかを返す |
| `Pipeline.Judge` | メソッド | パイプラインの状態を判断する |
| `Job.closeAs` | メソッド | step を status で終わらせる書き込みを作る |
| `Pipeline.result` | メソッド | 全部の step が終わったパイプラインの状態を返す |
| `Pipeline.timedOut` | メソッド | 最初に成功しなかった step が、全体の制限時間のせいで終わったかを返す |

### [reasons.go](../../../watcher/src/workload/model/reasons.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `reasonMessage` | 関数 | reasonMessages は、理由の code ごとの、決まった日本語の文 |
| `fatal` | 関数 | 待っても直らない理由かを返す |
| `orderReasons` | 関数 | code を、重複をまとめて、大事な順に並べた理由にする |
| `InstanceObservation.isCurrent` | メソッド | この Instance が、今のあるべき状態(版と再起動の回数)の Instance かを返す |
| `InstanceObservation.usable` | メソッド | 準備ができて 10 秒続いていて、消えている途中でないかを返す |
| `WorkloadObservation.usableCount` | メソッド | 使える Instance の数を返す |
| `WorkloadObservation.problemCodes` | メソッド | Instance に見つかった問題と、Deployment の問題の code を集める |
| `Workload.readinessFailing` | メソッド | 動き始めたのに、readiness が通らない状態が、起動の途中とは言えない長さ続いているかを返す |
| `Workload.carriedCodes` | メソッド | DB にある前の理由のうち、判断で付けた理由(deploy_timeout、instances_unavailable)を除いた code を返す |
| `Workload.wasDegraded` | メソッド | DB にある状態が、今の generation を見て判断した degraded かを返す |
| `Workload.deployTimeout` | メソッド | 反映を待つ時間を返す |

### [workload.go](../../../watcher/src/workload/model/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Reason` | 構造体 | 状態の理由(workloads.reasons の1項目) |
| `ReadinessCheck` | 構造体 | 実際に使う readiness の、起動の遅れを判断するための項目 |
| `Workload` | 構造体 | DB に書かれた Workload のうち、watcher が状態を判断するのに要るもの |
| `Workload.Namespace` | メソッド | Workload がある namespace 名を返す |
| `Workload.Action` | メソッド | この Workload にこの回に行うことを決める |
| `Workload.settled` | メソッド | 反映が終わった後(settled_generation が generation と同じ)かを返す |
| `Workload.sameGeneration` | メソッド | DB にある状態が、今の generation を見て判断したものかを返す |

### [workload_state.go](../../../watcher/src/workload/model/workload_state.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadState` | 構造体 | Kubernetes を見て判断した Workload の状態 |
| `Workload.Matches` | メソッド | DB にある状態が、判断した状態と同じかを返す |
| `sameInt` | 関数 | 2つの int のポインターが、どちらも nil か、同じ値かを返す |
| `sameInt64` | 関数 | 2つの int64 のポインターが、どちらも nil か、同じ値かを返す |
| `sameTime` | 関数 | 2つの時刻のポインターが、どちらも nil か、同じ時刻かを返す |
| `sameReasons` | 関数 | 2つの理由の並びが、順番まで同じかを返す |

## watcher/src/workload/repository

Workload(job を含む) について watcher が読み書きする DB の操作を持つ

### [event.go](../../../watcher/src/workload/repository/event.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `workloadEventRow` | 構造体 | workload_events に足す1行 |
| `WorkloadRepository.updateWithEvent` | メソッド | Workload の状態の列を書き、event があれば、同じトランザクションで履歴に足す |
| `workloadEventRow.append` | メソッド | 直前の1件と中身が違うときだけ、履歴に足す |

### [job.go](../../../watcher/src/workload/repository/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `jobView` | 構造体 | watcher が読む job の列 |
| `WorkloadRepository.ListJobs` | メソッド | DB にあるすべての job の Workload を、作った順に返す |
| `jobView.job` | メソッド | 読んだ行を model の値にする |
| `WorkloadRepository.UpdateJobState` | メソッド | job の状態と結果を1回の更新で書く |

### [pipeline.go](../../../watcher/src/workload/repository/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `pipelineView` | 構造体 | watcher が読む pipelines の列と、Tenant が削除中かどうか |
| `stepView` | 構造体 | step の列と、属するパイプライン |
| `WorkloadRepository.ListPipelines` | メソッド | 判断の要るパイプライン(終わっていないものと、削除を受け付けたもの)を、step と一緒に返す |
| `WorkloadRepository.CloseStep` | メソッド | step を終わらせる |
| `WorkloadRepository.FinishPipeline` | メソッド | 終わったパイプラインの状態を書く |
| `WorkloadRepository.DeletePipeline` | メソッド | 削除を受け付けたパイプラインの行を、step と workspace の行が全部消えた後で消す |

### [workload.go](../../../watcher/src/workload/repository/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `workloadView` | 構造体 | watcher が読む workloads の列と、Tenant が削除中かどうか |
| `WorkloadRepository` | 構造体 | Workload の状態の読み書き |
| `NewWorkloadRepository` | 関数 | WorkloadRepository を作る |
| `WorkloadRepository.List` | メソッド | DB にあるすべての long_running の Workload を作った順に返す(job は段階 4) |
| `workloadView.workload` | メソッド | 読んだ行を model の値にする |
| `workloadView.readiness` | メソッド | 実際に使う readiness(省いたときの、ポートへの TCP 接続を含む)の、起動の遅れの判断に使う項目を返す |
| `WorkloadRepository.UpdateState` | メソッド | 判断した状態を1回の更新で書く |
| `WorkloadRepository.Delete` | メソッド | 消え終わった Workload の行を消す |

## watcher/src/workload/service

Workload(job を含む) の様子を DB に書き戻す手順を持つ

### [job.go](../../../watcher/src/workload/service/job.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `JobStore` | interface | job の読み書き(repository が満たす) |
| `JobObserver` | interface | Kubernetes にある job のものの様子を読む(cluster が満たす。読むだけ) |
| `JobStep` | 構造体 | job の状態と結果を DB に書き戻す仕事(shared/service の Step) |
| `NewJobStep` | 関数 | JobStep を作る |
| `JobStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `JobStep.Run` | メソッド | すべての job の状態を確かめて書き戻す |
| `JobStep.RunFor` | メソッド | 変わった1つだけを確かめて書き戻す |
| `JobStep.observeAll` | メソッド | only のもの(無ければ全部)を1つずつ確かめる |
| `JobStep.observe` | メソッド | 1つの job の様子を見て、必要なら DB に書く |

### [pipeline.go](../../../watcher/src/workload/service/pipeline.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `PipelineStore` | interface | パイプラインの読み書き(repository が満たす) |
| `PipelineStep` | 構造体 | パイプラインの状態と制限時間を判断して DB に書く仕事(shared/service の Step) |
| `NewPipelineStep` | 関数 | PipelineStep を作る |
| `PipelineStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `PipelineStep.Run` | メソッド | すべてのパイプラインを確かめる |
| `PipelineStep.observe` | メソッド | 1つのパイプラインを判断して書く |
| `PipelineStep.judge` | メソッド | step を終わらせるか、パイプラインを終わらせる |

### [workload.go](../../../watcher/src/workload/service/workload.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `WorkloadStore` | interface | Workload の読み書き(repository が満たす) |
| `WorkloadObserver` | interface | Kubernetes にある Workload のものの様子を読む(cluster が満たす。読むだけ) |
| `WorkloadStep` | 構造体 | Workload の状態を DB に書き戻す仕事(shared/service の Step) |
| `NewWorkloadStep` | 関数 | WorkloadStep を作る |
| `WorkloadStep.Name` | メソッド | ログと区間に出す、仕事の名前 |
| `WorkloadStep.Run` | メソッド | すべての Workload の状態を確かめて書き戻す |
| `WorkloadStep.RunFor` | メソッド | 変わった1つだけを確かめて書き戻す |
| `WorkloadStep.observeAll` | メソッド | only のもの(無ければ全部)を1つずつ確かめる |
| `WorkloadStep.observe` | メソッド | 1つの Workload の様子を見て、必要なら DB に書く |
