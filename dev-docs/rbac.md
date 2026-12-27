# Kubernetes の権限(RBAC)

最終更新: 2026-12-27 01:37 JST

実行基盤の各サービスに許す、Kubernetes の種類と操作。設計は `dev-docs/concepts.md` にある。manifest は `deploy/base/system/rbac.yaml`(Fluent Bit は `fluent-bit/manifest.yaml`)で、ここの表とちょうど同じことを、E2E の `TestRBAC_ExactlyTheTable` が確かめる。

## 決まり

- 実行基盤のサービスは `launchs-system` namespace で動かし、サービスごとに ServiceAccount を分ける。乗っ取られたときに、そのサービスの権限だけで済ませるため。
- Tenant は後から増える namespace なので、権限は ClusterRole と ClusterRoleBinding で付ける。
- 使う種類と操作だけを許す。`*` は使わない。cluster-admin も使わない。
- 次の権限はどのサービスにも与えない。
  - RBAC の操作(Role、RoleBinding など)と、`bind`、`escalate`、`impersonate`。自分の権限を広げられないようにするため。
  - `pods/exec`、`pods/attach`、`pods/portforward`。動いているコンテナの中に入れないようにするため。
  - Node と、クラスタ全体の設定(StorageClass、RuntimeClass、IngressClass など)の変更。
- リーダーの選出は PostgreSQL のロックで行うので、Lease の権限は要らない。
- 更新は `update`(resourceVersion 付きの置き換え)で行い、`patch` は許さない。concepts.md の「manifest を作り直して置き換える」と、resourceVersion で二重のリーダーを防ぐ決まりに合わせるため。

## サービスごとの権限

### runner(読むだけ)

| 種類 | API グループ | 操作 | 使うところ |
|---|---|---|---|
| pods | `""` | get, list | Instance の一覧(`GET /workloads/{id}/instances`) |
| namespaces | `""` | get(`resourceNames: [kube-system]`) | クラスタの ID の確認 |

- ログは DB から読むので、`pods/log` は要らない。

### reconciler(書き込み)

| 種類 | API グループ | 操作 | 使うところ |
|---|---|---|---|
| namespaces | `""` | get, list, watch, create, update, delete | Tenant。kube-system の UID の確認 |
| resourcequotas | `""` | get, list, watch, create, update, delete | Tenant の上限 |
| networkpolicies | `networking.k8s.io` | get, list, watch, create, update, delete | Tenant の通信の制限、API を呼べる Workload の例外 |
| deployments | `apps` | get, list, watch, create, update, delete | `long_running` の Workload |
| jobs | `batch` | get, list, watch, create, update, delete | `job` の Workload。update は止めた状態(`suspend: true`)から動かすときだけ使う |
| services | `""` | get, list, watch, create, update, delete | Workload のポート |
| persistentvolumeclaims | `""` | get, list, watch, create, update, delete | Volume。容量を増やすのに update を使う |
| ingresses | `networking.k8s.io` | get, list, watch, create, update, delete | Route |
| configmaps | `""` | create, delete | 版ごとの設定 |
| secrets | `""` | create, delete | 版ごとの秘密の値、イメージの認証(`image_pull_auth`)、Workload の鍵 |

- ConfigMap と Secret には、読む権限(get、list、watch)を与えない。全 namespace の Secret を API で読めないようにするため。
  - 版ごとの ConfigMap と Secret は `immutable: true` で中身が変わらず、名前に持ち主の Deployment の UID が入るので、あるかどうかを読まなくてよい。作って `AlreadyExists` が返れば、作ってあるとみなす。
  - 持ち主(Deployment か Job)の ownerReferences を付けるので、DB に無いものを消すときも、持ち主を消せば Kubernetes が消す。
- 作る順番: ConfigMap と Secret の持ち主に Deployment(か Job)の UID が要るが、Deployment を先に作ると、ConfigMap と Secret ができる前に Pod が起動しようとして `CreateContainerConfigError` になる(watcher はこれをすぐに失敗と判断する)。そこで次の順で作る。
  - 新しい Workload: Deployment を `replicas: 0`(Job は `suspend: true`)で作る → その UID を持ち主にして ConfigMap と Secret を作る → Deployment の `replicas` を `count` にする(Job は `suspend: false` にする)。
  - 新しい版: Deployment は既にあるので、先に新しい版の ConfigMap と Secret を作り、その後で Deployment を置き換える。
  - watcher は、DB の `count` が 1 以上なのに Deployment が `replicas: 0` の間と、Job が `suspend: true` の間を、作っている途中とみなす(`stopped` にしない)。
- Pod の権限も与えない。job を消すときは、Job を消せば Pod は Kubernetes が消す。再起動は Pod のひな形の注釈で行う。
- ConfigMap、Secret、Service の ownerReferences には `blockOwnerDeletion: true` を付ける。Deployment を Foreground で消すと、これらが消え終わるまで Deployment が残るので、watcher は Deployment が無くなったことだけを見れば、消え終わったと判断できる。

### migrate(読むだけ)

| 種類 | API グループ | 操作 | 使うところ |
|---|---|---|---|
| namespaces | `""` | get(`resourceNames: [kube-system]`) | クラスタの ID の記録と確認 |

- 作り方の移行(置き換え)は、reconciler のイメージの `migrate-manifests` が、reconciler の ServiceAccount で行う(2026-12-23 に変更。manifest の組み立てが reconciler にあるため)。そのため、migrate に書き込みの権限は要らない。
- Kubernetes のバージョンの確認は `/version` を読むだけで、どの認証済みの利用者にも許されている(`system:discovery`)ので、権限を足さない。

### watcher(読むだけ)

| 種類 | API グループ | 操作 | 使うところ |
|---|---|---|---|
| namespaces | `""` | get, list, watch | Tenant の状態、削除の完了 |
| resourcequotas | `""` | get, list, watch | Tenant ができたか |
| networkpolicies | `networking.k8s.io` | get, list, watch | Tenant ができたか |
| deployments | `apps` | get, list, watch | `long_running` の状態、反映の完了、削除の完了 |
| jobs | `batch` | get, list, watch | `job` の結果、削除の完了 |
| pods | `""` | get, list, watch | `ready_count`、失敗の理由(`OOMKilled` など)、古い版の Instance が無くなったか(鍵を使えなくする) |
| persistentvolumeclaims | `""` | get, list, watch | Volume の状態、容量 |
| ingresses | `networking.k8s.io` | get, list, watch | Route の状態 |
| events | `""` | get, list, watch | 失敗の理由(空きノードが無い、上限超過など)。段階 3 は Deployment と Pod の条件から判断し、Event は読まない。段階 5 で要るかを決める |
| nodes/stats | `""` | get | CPU とメモリの使用量(各ノードの kubelet の `/stats/summary`) |

- kubelet には直接つなぐ。API サーバーの中継(`nodes/proxy`)は、どのコンテナの中でもコマンドを実行できる権限なので付けない。ノードの住所は Pod から分かるので、`nodes` も読まない。
- 3 秒ごとに読み直す今の作りではなく、watch で変化を受け取る(Kubernetes の informer)。API サーバーへの負荷を減らすため。
- ConfigMap、Secret、Service は読まない。消え終わったかは、持ち主の Deployment か Job で判断する。

### Fluent Bit(Kubernetes は読むだけ)

| 種類 | API グループ | 操作 | 使うところ |
|---|---|---|---|
| pods | `""` | get, list, watch | ログに Pod のラベル(`launchs.org/tenant-id` など)を付ける |
| namespaces | `""` | get, list, watch | 同上 |

- 各ノードのログファイルを読むため、ホストのディレクトリ `/var/log/containers` と `/var/log/pods`(前者のファイルは後者へのシンボリックリンク)だけを、読み取り専用でマウントする。`/var/log` ごとは渡さない。
- ホストへ書くのは、読んだ位置(`tail.db`)と、送れない間に溜めるファイルを置く `/var/lib/fluent-bit`(hostPath、書き込み)だけ。ここは Fluent Bit だけが使う。
- root(`runAsUser: 0`)で動かすのは、ログのファイルを root が所有していて、ホストの `/var/lib/fluent-bit` に書くため。`allowPrivilegeEscalation: false`、`readOnlyRootFilesystem: true`、capabilities をすべて外すことで、他の権限は与えない。`launchs-system` の中だけで動かし、Tenant の namespace には置かない。

### logger(権限なし)

- Kubernetes を使わないので、ServiceAccount のトークンを渡さない(`automountServiceAccountToken: false`)。

## 利用者のコンテナ

- 各 Tenant の namespace の `default` ServiceAccount で動かし、トークンを渡さない(`automountServiceAccountToken: false`)。Kubernetes の API を呼べないようにするため。
- 実行基盤の API を呼ぶ Workload は、Kubernetes のトークンではなく、Workload の鍵(`LAUNCHS_API_TOKEN`)を使う。

## 受け入れているリスク

- reconciler は全 namespace に Deployment や Job を作れる。乗っ取られると、kube-system などにも Pod を作り、その namespace の Secret をマウントして読めるので、クラスタ全体が取られる。
  - RBAC では namespace をラベルで絞れないため、RBAC だけでは防げない。
  - ValidatingAdmissionPolicy で Tenant の namespace だけに絞る案と、Tenant ごとに RoleBinding を作る案は、2026-12-19 に採らないと判断した。必要になったら ValidatingAdmissionPolicy を足す(k3s v1.34 で使える)。
  - それまでは、reconciler を外から触れないようにして守る(API を持たない、reconciler への通信を NetworkPolicy で塞ぐ、イメージを digest で固定する)。
- runner と watcher は全 namespace の Pod を読める。Pod には、ConfigMap や Secret を使わずに直接書いた環境変数が含まれるので、他の namespace の Pod のものも読める。
