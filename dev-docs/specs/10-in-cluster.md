# 段階 10: クラスタの中で動かす

- 状態: 承認済み(2026-12-23。利用者が承認を Claude に任せ、見直した上で承認した)
- ブランチ: `dev/in-cluster`
- 元の計画: `dev-docs/plan.md` の段階 10

## 目的

実行基盤を、`launchs-system` namespace の中で、`dev-docs/rbac.md` の権限だけで動かす。今までの E2E は管理者の kubeconfig で動いていたので、権限が足りているかを、ここで初めて確かめる。

## 決めること

権限は `rbac.md`、通信の制限の考え方は `concepts.md` で決まっているので、ここに写さない。

| 問い | 決めたこと |
|---|---|
| manifest の置き場所と道具 | リポジトリの直下の `deploy/`。kubectl に入っている kustomize だけを使う(道具を増やさない)。`base/` が共通、`k3s/` が検証用の上書き。本番は、`base/` を元に自分の上書きを作る |
| 分け方と順番 | `system`(Namespace、ServiceAccount、権限、NetworkPolicy)→ `migrate`(Job)→ `migrate-manifests`(Job)→ `services`(Deployment と Service)。1つの apply では「終わるまで待つ」を表せないので、分けて順に適用する。更新のときは、先に runner、reconciler、watcher を 0 台にする(9b の決定) |
| PostgreSQL | クラスタの外に置く(実行基盤は DB を運用しない)。検証用では、今までどおり Docker のコンテナ |
| 秘密の値 | Secret `launchs-secrets` を、運用する人が作る。manifest には書かない。各 Pod には、要るキーだけを環境変数で渡す(watcher は暗号化の鍵を持たない、など) |
| Workload から API への通信 | URL は Service の名前(`http://runner.launchs-system.svc.cluster.local:8080`)。NetworkPolicy は、Service の IP ではなく、変換した後の Pod の IP で判断される。Pod の IP は変わるので、範囲ではなく、namespace と Pod のラベルで許す。環境変数 `LAUNCHS_API_NAMESPACE` を足し、`LAUNCHS_API_CIDRS` とどちらか1つを必須にする(両方と、どちらも無いのは、起動しない) |
| `launchs-system` に入る通信 | 全部塞いだ上で、runner は、実行基盤の Tenant の namespace の、ラベル `launchs.org/api-access=true` の Pod からだけ、logger は Fluent Bit からだけ許す。PaaS から runner への通信は、PaaS の置き場所で違うので、上書きで足す |
| Pod の権限 | root でない、書き込めないルート、権限の追加なし、capabilities なし、seccomp RuntimeDefault。Kubernetes のトークンは、logger には渡さない |
| 台数 | `base` は、どれも 2 台。検証用は 1 台(runner を 2 台にすると、回数の制限が 2 倍緩くなり、E2E が不安定になるため) |
| 生きているかの確認 | runner と logger の `/healthz` は DB も見るので、readiness だけに使う。liveness に使うと、DB が落ちたときに全部が再起動を繰り返す。liveness は、待ち受けのポートへの接続だけにする。reconciler と watcher は通信を受けないので、`healthcheck` サブコマンドを readiness にして、入れ替えのときに、つながらない版で全部を置き換えないようにする |
| 検証用の環境の入口 | runner と logger を NodePort にし、k3s のコンテナのポートとして、今までと同じ `127.0.0.1` の番号に出す。logger に E2E から届くよう、検証用の上書きだけが、Docker のネットワークからの通信を許す(Tenant からこの範囲への通信は、もともと塞いである) |
| イメージ | 手元でビルドし、`docker save` で k3s に入れる。レジストリは立てない |
| compose の形(`task up`) | 残す。実行基盤のコードを手元で直すときに使うため |

## 作るもの

- `deploy/base/`、`deploy/k3s/`
- reconciler の `LAUNCHS_API_NAMESPACE`
- `task k3s:up` を、k3s の中に置く形にする
- E2E: 止める、起動する、ログを読む、移行をもう一度動かす、を Kubernetes の操作にする

## 受け入れ条件

- [ ] 段階 0 から 9 の E2E が、k3s の中の実行基盤で全部通る
- [ ] (E2E)各 ServiceAccount にできることが、`rbac.md` の表とちょうど同じ(多くも少なくもない)
- [ ] (E2E)利用者の Workload から、logger と Fluent Bit に届かない。`api_permissions` を持つものからも届かない
- [ ] (E2E)`api_permissions` を持つ Workload だけが、runner の API に届く
- [ ] (単体)`LAUNCHS_API_NAMESPACE` と `LAUNCHS_API_CIDRS` は、ちょうど1つだけ
- [ ] `task check` と `task e2e` が通る

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| Secret を読む、`pods/exec`、`patch`、権限の操作、ノードは、どの ServiceAccount にもできない | `rbac.md` の決まり | E2E(SubjectAccessReview) |
| 表にある操作は、全部できる | `rbac.md` の表 | E2E(同上) |
| 届かないことの確認は、同じ Pod から届くはずの先にも届くことと、一緒に確かめる | `testing.md` | E2E |
| namespace で許す NetworkPolicy の形 | 決めること | 単体(正解の YAML) |

## やらないこと

- 出ていく通信の制限(`launchs-system` から外へ)。runner はどのレジストリにもつなぐため、絞っても効果が小さい。
- Helm の chart、イメージの配布、PostgreSQL の manifest。

## リスクと注意

- reconciler は、全部の namespace に Pod を作れる(`rbac.md` の「受け入れているリスク」)。
- k3s の標準の NetworkPolicy は、Pod の起動から約 1 秒は効かない(`concepts.md` の前提)。`launchs-system` に入る通信も同じ。
- RuntimeClass(gVisor)を指定して動くことは、この環境では確かめられない。
