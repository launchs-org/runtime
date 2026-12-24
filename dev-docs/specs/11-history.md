# 段階 11: 履歴

- 状態: 承認済み(2026-12-23)
- ブランチ: `watcher/events`
- 元の計画: `dev-docs/plan.md` には無い。段階 10 の後に、利用者の指摘で足した

## 目的

いつ落ちて、いつ直ったか、消えた Instance がなぜ終わったかを、後から API で調べられるようにする。今は `workloads` に今の状態しか無く、消えた Pod の終了コードはどこにも残らない。

## 決めること

| 問い | 決めたこと |
|---|---|
| 何を残すか | 状態の履歴と、終わった Instance の 2 種類(利用者が承認) |
| 保存期間 | 既定 30 日(`EVENT_RETENTION_DAYS`)。Workload ごとに 1000 件まで(落ちて直るのを繰り返す Workload が、DB を埋めないように) |
| デプロイ、台数の変更、再起動の残し方 | 別の種類の記録にはせず、履歴の各行に、そのときの台数、版、再起動の回数を入れる。書くのを watcher だけにするため(1つの表を2つのサービスが書かない) |
| 終わった Instance の拾い方 | watch の通知から。数秒ごとの読み直しでは、終了コードが付いた直後に消える Pod を見られない |
| Workload を消したとき | 履歴も消える |
| Workload の鍵 | `workload.read` で読める(Instance の一覧と同じ) |

## 作るもの

| 層 | ファイル | 中身 |
|---|---|---|
| migrate | `migrate/migration/00012_history.sql` | `workload_events`、`instance_exits` |
| shared | `shared/kube/cache.go` | Pod の変化を渡す `HandlePods` |
| watcher | `watcher/src/workload/model/event.go`、`watcher/src/history/model/instance_exit.go` | 履歴を残すかの判断、終わった理由 |
| watcher | `watcher/src/history/cluster/instance_exit.go` | 変化から終了を集める |
| watcher | `watcher/src/workload/repository/event.go`、`watcher/src/history/repository/history.go` | 書き込みと、古いものの削除 |
| watcher | `watcher/src/history/service/instance_exit.go`、`watcher/src/history/service/history_cleanup.go` | Step |
| runner | 各層の `history.go` | 2 つの一覧の API |

## 受け入れ条件

- [x] (E2E)Instance を1つ消すと、2 台 → 1 台 → 2 台が履歴に残る
- [x] (E2E)消えた Instance の理由と終了コードが残り、その名前でログを読める
- [x] (E2E)同じ Instance の中で落ちるたびに、終了コードが残る
- [x] (E2E)job の終わりが残る
- [x] (DB)状態と履歴は、両方書かれるか、どちらも書かれない。同じ変化は 1 件
- [x] (DB)古いものと、件数を超えたものだけが消える

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 変わったときだけ履歴ができる | 利用者から見て変わるたびに 1 件 | 単体 |
| 終わり方ごとの理由 | openapi.yaml の InstanceExit | 単体 |
| 削除を求められる前に落ちていたものを `stopped` にしない | 同上 | 単体 |
| 同じ終了を何度見ても 1 行 | database.md の `instance_exits` | 単体、DB |
| 1 件書けなくても残りを書き、次の回でやり直す | 1 つの失敗で他を止めない | 単体 |
| 同じ時刻の行があっても、抜けも重複も無くたどれる | 一覧の cursor | DB |
| 応答の形、400、404 | openapi.yaml | 単体 |

## やらないこと

- 期間や理由での絞り込み、Tenant 全体の一覧、通知(webhook)。
- 誰が台数を変えたか、だれが Pod を消したか(監査)。
- この段階より前に終わったものの復元。

## リスクと注意

- watcher が 1 台も動いていない間に消えた Instance は残らない。2 台以上なら、リーダーの交代の間も残る(記録は全台が行う)。
- 表が増えるだけなので、前の版の実行基盤に戻しても動く。
