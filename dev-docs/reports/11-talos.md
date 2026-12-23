# 検証用の Talos で動かした報告書

- 手順: `task talos:up`(`deploy/talos/apply.sh`)
- 日付: 2026-12-23
- 環境: Talos v1.14.4、Kubernetes v1.36.3、Cilium 1.20.1、Longhorn、control plane 1 台と worker 3 台

## まとめ

実行基盤を 2 台ずつで動かし、API から Tenant、Volume、Route、Workload の鍵まで確かめた。k3s では見つからなかった問題が 4 つあり、直した。

## 見つけて直したもの

| 問題 | 直し方 |
|---|---|
| Kubernetes 1.36 が、動かせる範囲の外だった | 1.36.3 の k3s で E2E を全部通し、範囲を広げた |
| クラスタのドメインが `cluster.local` でなく、`internal_address` が引けない名前になる | 環境変数 `CLUSTER_DOMAIN`。manifest の中のアドレスは `.svc` で止める |
| Datadog がすべての Pod に `hostPath` を差し込み、`baseline` に断られて1つも動かない | launchs と Tenant の Pod に、外す目印を付ける規則(`deploy/talos/infra/no-injection.yaml`) |
| Talos は、指定の無い namespace に `baseline` を強制し、Fluent Bit が動けない | `launchs-system` だけ `privileged` にする上書き |

## 確かめたもの(API から、手順のスクリプトで 1 回ずつ)

| 確かめたこと | 結果 |
|---|---|
| 共有の Volume を、3 つのノードの Workload が同時に使う。root でない利用者(uid 101)が書ける(`fsGroup`) | 通った |
| 容量を 1GiB から 2GiB に増やす | 共有 22 秒、専有 64 秒 |
| PostgreSQL の Instance を消しても、データが残る | 通った |
| 同じ Tenant、DNS、インターネットには届く。別の Tenant、Kubernetes の API、ノード、メタデータ、runner、実行基盤の DB、レジストリには届かない | 通った |
| Route で、クラスタの外から届く | 通った |
| reconciler と watcher のリーダーの Pod を消すと、もう 1 台が引き継ぐ | 台数の変更は 4 秒、状態の記録は 18 秒で反映 |
| Workload の鍵で、許した Workload だけを読み、台数を変えられる | 通った |
| Tenant を消すと、namespace、行、PV が無くなる | 通った |

## レビューの指摘と対応

| 見つけ方 | 重さ | 指摘 | 対応 |
|---|---|---|---|
| /code-review(low) | 必須 | 差し込みを外す規則が効くのを待つ所で、1 回目の失敗でスクリプトが止まる | 失敗も「まだ効いていない」として、やり直す |
| 同上 | 必須 | 値の作成や読み取りに失敗すると、空の値の Secret が残り、やり直しても直らない | 値を先に作り、空なら Secret を作る前に止める |

## 気づいたこと

- 共有の Volume の最初のマウントに約 6 分かかり、`running` になるのが遅れた。Longhorn が作る Pod に Datadog が計測用のイメージを差し込み、その取得を待っていた。launchs の問題ではないので、直していない(`dev-docs/operations.md`)。

## 確かめていないこと

- gVisor(このクラスタに RuntimeClass が無い)。
- Pod の起動の直後から通信の制限が効くこと(Cilium)。
- E2E の全部。k3s のコンテナの中を操作するものがあるので、このクラスタには流していない。
- ノードを止めたときの動き。
