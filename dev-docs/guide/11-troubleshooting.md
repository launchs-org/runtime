# 11. 困ったとき

最終更新: 2026-12-24 21:47 JST

[← 本番に出す](10-production.md) | [目次](README.md)

- [準備](#準備)
- [lint とコミット](#lint-とコミット)
- [テスト](#テスト)
- [検証環境と起動](#検証環境と起動)
- [Workload が running にならない](#workload-が-running-にならない)

## 準備

### clone や IDE が「unknown object format」と言う

このリポジトリは SHA-256 形式。Git を 2.42 以上に上げる。GUI の道具が対応していなければ、コマンドの `git` を使う。

### ポートがぶつかる

普段の環境は `.env` の `POSTGRES_PORT` と `RUNNER_PORT` で変えられる。検証環境は 15433、16443、18080 で固定。

## lint とコミット

| 出た文 | 直し方 |
|---|---|
| 「main には直接コミットしません」 | `git switch -c サービス名/機能名` でブランチを切る。変更はそのまま付いてくる |
| 1 文字の名前 | 意味の分かる名前にする。よく使うものは[命名規則](05-coding.md#命名規則) |
| コメントが無い、名前から始まらない | `// 名前 は、...` の形で足す |
| depguard | 層の向きが逆か、サービスどうしの import。interface で受け取るか、`shared/` に移す |
| 文書が指しているファイルが無い | 文書の経路を直す |
| 列を書いてよいサービスでない | [database.md](../database.md) の表を見る。書く側を間違えているか、表への足し忘れ |
| カバレッジが足りない | `model` か `service` のテストを足す |
| gitleaks | 秘密の値を消す。コミット済みなら、**その値は漏れたとみなして作り直す** |

整形の違いだけなら `task fmt` で直る。

## テスト

| 症状 | 原因と直し方 |
|---|---|
| `TEST_DATABASE_URL` が無いと言われる | `task test` を使うか、[テストと検証](07-testing.md#単体テストと-db-のテスト)のとおりに渡す |
| DB のテストが「no test files」になる | `-tags dbtest` を付ける |
| manifest のテストが落ちる | 意図した変更なら、その機能の `testdata/`(`reconciler/src/workload/cluster/testdata/` など)の正解を直す |
| E2E が古い動きのまま | `task k3s:up` でイメージを作り直す |
| CI の E2E だけが落ちる | 遅い環境で順番が変わることがある。まずログで `--- FAIL` を探す。やり直して通っても、待ち方がおかしくないかを見る |

## 検証環境と起動

### br_netfilter を読み込めない

ホストで `sudo modprobe br_netfilter` を実行し、もう一度 `task k3s:up`。これが無いと、通信の制限が正しく効かないおそれがあるので、わざと止めている。

### 起動したサービスがすぐ止まる

`docker compose logs migrate runner reconciler watcher` の最後の行を見る(検証環境なら `task k3s:logs`)。

| ログ | 直し方 |
|---|---|
| 「〜が設定されていません」 | `.env` に書く([環境と設定](09-environments.md#普段の環境を使う)) |
| DB のクラスタと違う | つなぐ先が変わっている。意図したものか確かめる。手元の DB を捨ててよければ `docker compose down --volumes`(**データが消える**) |
| Kubernetes のバージョンが範囲の外 | 対応する版(1.32 から 1.36)のクラスタを使う |
| missing (out-of-order) migration | 番号の小さい SQL が後から入った。番号をずらす。ブランチを行き来しただけなら、手元の DB を作り直す |

どうしても直らなければ `task k3s:down` で消して、作り直す。

## Workload が running にならない

1. API で `status` と `reasons` を見る。

   | 理由 | よくある原因 |
   |---|---|
   | `image_pull_failed` | ノードがイメージを取れない |
   | `crash_loop` | 起動してすぐ終わる。コンテナのログを見る |
   | `oom_killed` | `memory_mib` が足りない |
   | `readiness_failed` | ポートの番号が違う、起動が遅い |
   | `quota_exceeded` | Tenant の上限。上限を上げるか、台数を減らす |
   | `unschedulable` | 置けるノードが無い |
   | `deploy_timeout` | 時間内に終わらなかった。並んでいる他の理由を先に見る |

2. `progressing` のまま動かないなら、reconciler と watcher のログを見る。
3. Kubernetes を直接見る。namespace は `t-<Tenant の id>`。

   ```sh
   task k3s:kubectl -- get pods -n t-<Tenant の id>
   task k3s:kubectl -- describe pod -n t-<Tenant の id> <Pod の名前>
   task k3s:kubectl -- logs -n t-<Tenant の id> <Pod の名前>
   ```
