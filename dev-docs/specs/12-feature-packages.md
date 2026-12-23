# 段階 12: 機能ごとの分割

- 状態: 承認済み(2026-12-23。まず Volume だけを移して測る)
- ブランチ: `dev/feature-packages`
- 元の計画: 利用者の依頼(2026-12-23)。「k8s の抽象化層、service、controller に分け、interface だけで結び、変えた部分だけを確かめればよい形にする」

## 目的

1 つの機能を足す、直すときに、その機能のディレクトリだけを読み、変え、確かめればよい形にする。API と DB の形、動きは変えない。

## 今の形(2026-12-23 に調べた)

できていること:

- controller、service、repository、cluster の層に分かれ、service と controller は interface で受け取る。
- Kubernetes のライブラリを使うのは、各サービスの `cluster` と `shared/kube` だけ。

足りないこと:

| 問題 | 実測 |
|---|---|
| 機能を足すたびに、全員が使うファイルを触る | main へのマージのうち、`compose.yaml` 21 回、`Taskfile.yml` 19 回、`compose.k3s.yaml` 16 回、runner の `config.go` 15 回、`router.go` 10 回、`error.go` 7 回 |
| 1 つのパッケージに全部の機能が入っている | `runner/src/model` は 41 ファイル、3891 行。どの機能を変えても、runner の全部の層のテストが対象になる |
| service と model に Kubernetes の言葉が残る | コメントを除いて 113 行(`DeploymentFound` など) |
| そのため、E2E を絞れない | 直近のマージ 16 本のうち、絞れるのは 2 本 |

## 決めること

| 問い | 案 |
|---|---|
| 分け方 | 機能が先、層が後(`runner/src/volume/{controller,service,model,repository}`)。層の決まりと lint は、そのまま使える |
| 進め方 | Volume で 1 回試し、読む量と確かめる時間が減ることを測ってから、残りに広げる |

## 作るもの

1 行が 1 つの PR。どれも動きを変えないので、今あるテストを変えずに通す(置き場所だけ移す)。

| 順番 | 中身 | 減らすもの |
|---|---|---|
| 1 | 登録の表: 機能の controller が、パス、処理、Workload の鍵で使うときの権限の一覧を返し、`router.go` は並べるだけにする。権限を書かなければ PaaS の鍵だけ。エラーの code への対応も機能の側に置く | `router.go`、`access.go`、`error.go` |
| 2 | 設定: 既定値のある環境変数は `config.go` だけに書き、compose と Taskfile には書かない(必須のものと、検証用に値を変えるものだけを書く) | `compose.yaml`、`compose.k3s.yaml`、`Taskfile.yml` |
| 3 | Volume を `runner/src/volume/` に移す(試し) | 読む量、確かめる範囲 |
| 4 | 残りを移す(route、log、history、job、api_key、tenant、workload)。reconciler と watcher も同じ分け方にする | 同上 |
| 5 | service と model に残る Kubernetes の言葉を、実行基盤の言葉に直す | 別の基盤で動かすときに変える所 |

- 機能どうしは import しない(lint で止める)。ほかの機能のことを知りたいとき(Volume が使用中かなど)は、使う側が interface を置き、`wire.go` でつなぐ。
- interface を満たす側(repository、cluster)のテストで、interface のコメントに書いた約束を確かめる。約束が守られていれば、使う側は確かめ直さなくてよい。
- 2 つの機能の行を 1 つのトランザクションでロックする所(Volume を使う Workload の作成など)は、無理に分けず、今のロックの順番のまま Workload の側に残す。

## 変えても確かめなくてよい、にはならないもの

- `shared`、SQL、manifest、`workload` と `tenant` は、ほかの機能の土台なので、変えたら全部を確かめる。
- main に入った後は、いつも全部を流す。

## 受け入れ条件

- [ ] (単体テスト)権限を書かずに登録した API は、Workload の鍵では 403 になる
- [ ] (lint)機能どうしの import を足すと失敗する
- [ ] (CI)Volume だけを変えた PR で、流れる E2E が Volume と最小限だけになる
- [ ] (E2E)動きが変わっていない(今あるテストが全部通る)
- [ ] 段階 3 の前後で、Volume を直すときに読む行数と、`task check:changed` の時間を比べて報告書に書く
