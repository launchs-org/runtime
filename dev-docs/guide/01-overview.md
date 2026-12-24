# 1. 全体像

最終更新: 2026-12-25 01:55 JST

[← 目次](README.md) | [次: 環境を作る →](02-setup.md)

- [launchs とは](#launchs-とは)
- [仕組みを 1 枚で](#仕組みを-1-枚で)
- [サービス](#サービス)
- [覚えておく用語](#覚えておく用語)
- [今できること](#今できること)

## launchs とは

Kubernetes を知らなくても、コンテナを動かし続けられるようにする**実行基盤**。使う側は「このイメージを 3 台動かす」と API に伝えるだけで、実行基盤がそのとおりに保ち、状態を返す。

利用者向けの PaaS は、この上に、別のリポジトリ [paas-v3](https://github.com/launchs-org/paas-v3) で作る。アプリ、ドメイン、課金などは PaaS の仕事で、この実行基盤は扱わない。

## 仕組みを 1 枚で

```mermaid
flowchart LR
    paas[PaaS] -->|API| runner
    runner -->|あるべき状態を書く| db[(PostgreSQL)]
    db -->|読む| reconciler
    reconciler -->|作る、変える、消す| k8s[Kubernetes]
    k8s -->|読む| watcher
    watcher -->|実際の状態を書く| db
    k8s -->|コンテナの出力| fluent[Fluent Bit]
    fluent -->|送る| logger
    logger -->|ログを書く| db
```

大事な考え方は 3 つ。

1. **DB が常に正。** API は DB に「あるべき状態」を書くだけで、すぐに `202` を返す。Kubernetes への反映は後から行われる。
2. **繰り返し合わせる。** reconciler は数秒ごとに DB と Kubernetes を見比べ、違えば直す。途中で落ちても、次の回が続きをやる。
3. **向きで分ける。** Kubernetes に書くのは reconciler だけ(将来は migrate も)、状態を DB に書き戻すのは watcher だけ。同じ列を 2 つのサービスが書かない。

## サービス

| サービス | 役割 | 動き方 |
|---|---|---|
| `migrate` | Kubernetes のバージョンの確認、DB のマイグレーション、DB とクラスタの組み合わせの記録 | 最初に 1 回だけ動いて終わる |
| `runner` | API サーバー。入力を確かめて DB に書く | 動き続ける |
| `reconciler` | DB → Kubernetes | 動き続ける。複数台でも働くのは 1 台(リーダー)だけ |
| `watcher` | Kubernetes → DB | 同上 |
| `logger` | Fluent Bit から届いたコンテナのログを DB に書く。古いログの片付けはリーダーの 1 台が行う | 動き続ける。Kubernetes には触らない |

PaaS はこのリポジトリには無い(paas-v3 で作る)。

## 覚えておく用語

| 用語 | 意味 | Kubernetes では |
|---|---|---|
| Tenant | 利用者の区切り。Tenant どうしは通信できない | Namespace、NetworkPolicy、ResourceQuota |
| Workload | 動かすものの本体。名前と台数を持つ | Deployment、Service |
| Spec | 何を動かすか(イメージ、環境変数、ポートなど)。版があり、作ったら変えない | Pod のひな形、ConfigMap、Secret |
| Instance | 実際に動いている 1 つ | Pod |
| 版(`spec_version`) | Spec の番号。中身を変えてデプロイするたびに増える | |
| `generation` | あるべき状態を変えた回数。`observed_generation` が追いつくまでは反映の途中 | |

Kubernetes の言葉は `cluster` パッケージの中だけで使う。全部の用語は [concepts.md](../concepts.md) にある。

## 今できること

| 段階 | 内容 | 状態 |
|---|---|---|
| 0 | 土台(認証、リーダーの選出、監視) | 済み |
| 1 | Tenant | 済み |
| 2 | Workload の作成、台数の変更、削除 | 済み |
| 3 | デプロイ、巻き戻し、再起動、ヘルスチェック、失敗の判断 | 済み |
| 7a | ログを集めて保存する | 済み(API で取るのは 7b) |
| 6、8〜10 | Route、Workload の鍵、クラスタの中で動かす など | これから |

[concepts.md](../concepts.md) は完成形を書いた文書なので、**まだ無い機能も載っている**。今のコードの形は [architecture.md](../architecture.md)、残りの順番は [plan.md](../plan.md) を見る。
