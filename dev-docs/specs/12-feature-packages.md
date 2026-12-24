# 段階 12: 機能ごとの分割

- 状態: 承認済み(2026-12-23。まず Volume だけを移して測り、残りも同じ形に移す)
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
| 2 | (済み。手元で変えるときは `<サービス>/.env`)設定: 既定値のある環境変数は `config.go` だけに書き、compose と Taskfile には書かない(必須のものと、検証用に値を変えるものだけを書く) | `compose.yaml`、`compose.k3s.yaml`、`Taskfile.yml` |
| 3 | Volume を `runner/src/volume/` に移す(試し) | 読む量、確かめる範囲 |
| 4 | 残りを移す(route、log、history、job、api_key、tenant、workload)。reconciler と watcher も同じ分け方にする | 同上 |
| 5 | (済み。残したものは下の「Kubernetes の言葉」)service と model に残る Kubernetes の言葉を、実行基盤の言葉に直す | 別の基盤で動かすときに変える所 |

- 機能どうしは import しない(lint で止める)。ほかの機能のことを知りたいとき(Volume が使用中かなど)は、使う側が interface を置き、`wire.go` でつなぐ。
- interface を満たす側(repository、cluster)のテストで、interface のコメントに書いた約束を確かめる。約束が守られていれば、使う側は確かめ直さなくてよい。
- 2 つの機能の行を 1 つのトランザクションでロックする所(Volume を使う Workload の作成など)は、無理に分けず、今のロックの順番のまま Workload の側に残す。

## 変えても確かめなくてよい、にはならないもの

- `shared`、SQL、manifest、`workload` と `tenant` は、ほかの機能の土台なので、変えたら全部を確かめる。
- main に入った後は、いつも全部を流す。

## 受け入れ条件

- [x] (単体テスト)権限を書かずに登録した API は、Workload の鍵では 403 になる
- [x] (lint)機能どうしの import を足すと失敗する
- [ ] (CI)Volume だけを変えた PR で、流れる E2E が Volume と最小限だけになる(`tools/affected.py` に Volume のファイルを渡すと、そうなることは確かめた。実際の PR ではまだ)
- [x] (E2E)動きが変わっていない(今あるテストが全部通る)。2026-12-24、最後の #51 の後の main で全部通った
- [x] 段階 3 の前後で、Volume を直すときに読む行数と、`task check:changed` の時間を比べて書く(下の「Volume を移した結果」)

## Volume を移した結果(2026-12-23)

同じ機械で、`runner/src` の model の文を 1 行だけ変えて測った。

| | 移す前の置き方(Workload の model を変えた) | 移した後(Volume の model を変えた) |
|---|---|---|
| `task check:changed` | 47 秒 | 20 秒 |
| 流し直すテスト | runner のほとんど(6 パッケージ) | Volume の 4 つと `crosstest` |
| 関わるファイルの行数(テストを除く) | 2,238 行(Volume のファイル 748 行と、エラー、Tenant、router などの共有のファイル 1,490 行) | 1,288 行(Volume 805 行、`base` 483 行) |
| 流れる E2E | 層のファイル名から選ぶ | `TestVolume_` と最小限だけ |

- `base` を変えたときは、runner の全部(10 パッケージ、44 秒)が流れ直す。`base` には、2 つ以上の機能で要るものだけを置く。
- 2 つの機能にまたがるテストを `repository` に置いたままだと、Volume を変えるだけで 44 秒かかった。`crosstest` に分けて 20 秒になった。残りの機能を移すときも、同じようにする。
- テストは中身を変えずに移したが、マウントのテスト(`crosstest`)だけは、公開された入り口を使う形に補助を書き直した。確かめる内容は同じ。

## 残りの機能を移した記録

1 機能ずつ PR を分ける(利用者の承認: 2026-12-23)。

| 機能 | 状態 | 移すときに決めたこと |
|---|---|---|
| Route | 済み | 「Workload が無い、削除中」は 2 つ以上の機能で起きるので `base/rule` に置く。Workload の削除とポートの確認は、Workload の側に残す |
| 履歴 | 済み | 機能の API の一覧に権限(`Action`)を書けるようにした。Workload があるかは、Workload の機能を使わず、`base/table` の小さな問い合わせで確かめる |
| ログ | 済み | つなぎ続ける API の印(`Follow`)を一覧に足し、鍵ごとの追尾の制限は今までどおり `runner/src/controller/access.go` でかける |
| API の鍵 | 済み | 呼び出し元と権限の値は、Spec と、どの機能の controller も使うので `base/auth` に置く。鍵の確かめ方と回数の制限だけが `runner/src/api_key` |
| Tenant | 済み | Workload を作れるか(削除中か、数の上限)は、作成と同じトランザクションで Tenant をロックして確かめるので、Workload の側に、要る列だけを読む形で残す |
| Workload | 済み | Spec、job(Workload の種類の 1 つ)、Instance も一緒に移した。設定とレジストリも使う値(上限、イメージ、クラスタのドメイン)は `base/rule` に置く。一覧のように、パスに Workload の無い API を Workload の鍵に開く印(`Filtered`)を足し、`access.go` から API ごとの登録を無くした |

runner の後に、watcher と reconciler も同じ分け方にした(サービスごとに 1 つの PR)。

| サービス | 状態 | 移すときに決めたこと |
|---|---|---|
| watcher | 済み | 機能は tenant、volume、route、workload(job を含む)、history、api_key。状態の履歴(`workload_events`)は、状態と同じトランザクションで書くので Workload の側に置き、history は終わった Instance の記録と、古い履歴の片付けだけを持つ。Pod の読み方のうち、2 つ以上の機能が同じにするもの(終わった Pod を除く条件、メモリ不足の見分け方)は `watcher/src/base/pod` に置く。DB のテストの土台は `watcher/src/base/fixture` |
| reconciler | 済み | 機能は tenant、volume、route、workload(job、鍵、作り方の移行を含む)、cleanup。古い版と使えなくなった鍵の片付けは、ConfigMap と Secret の名前の付け方と切り離せないので Workload の側に置き、cleanup は interface(`VersionCleaner`)で呼ぶ。いつ片付けるかと、片付ける順番は変えていない。通信の制限の決まり(設定からも使う)、作る直前の確認、Tenant の失敗の伝え方は `reconciler/src/base/rule`、manifest の比べ方は `reconciler/src/base/manifest` に置く |

## Kubernetes の言葉

watcher が状態を判断する所の型と項目を、実行基盤の言葉に直した(`InstanceObservation`、`RouteObservation`、`VolumeObservation` など)。Kubernetes の言葉からの変換は `cluster` だけで行う。

わざと残したもの:

- migrate の Kubernetes のバージョンの確認と、`TenantID` の `Namespace`。Kubernetes そのものを扱うので、言い換えると意味が分からなくなる。
- 通信の制限の決まりにある、Ingress コントローラーの namespace。環境変数 `INGRESS_NAMESPACE` の値そのもの。
- API に出る文にある「PVC」「Ingress」「ConfigMap」「Kubernetes」。直すと応答が変わるので、動きを変えないこの段階では触らない。
- コメントの中の、なぜそう判断するかの説明(Deployment の数え方など)。
