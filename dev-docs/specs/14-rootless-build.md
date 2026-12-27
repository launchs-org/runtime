# 段階 14: rootless_build(job でイメージをビルドできるようにする)

- 状態: 承認済み(2026-12-27)
- ブランチ: `runner/rootless-build`
- 元の計画: なし(2026-12-26 の利用者との相談)

## 目的

PaaS が `job` で rootless の BuildKit を動かし、作ったイメージを自分のレジストリに置いて、Workload で動かせるようにする。
実行基盤は実行するだけで、git、ビルドの方法、レジストリの中身は知らない。

## 決めること

| 問い | 決めたこと |
|---|---|
| ビルドの道具(2026-12-26、利用者) | BuildKit。kaniko は使わない |
| 指定できるもの(2026-12-26、利用者) | 実行基盤は制限しない。イメージ、コマンド、env は普通の job と同じ。git の URL、commit、ブランチ、フォルダ、ビルド方法の扱いと制限は PaaS |
| レジストリ(2026-12-26、利用者) | PaaS が起動して持つ。runtime の `deploy/` に含めない |
| 古いイメージの掃除(2026-12-26、利用者) | 最初から入れる。レジストリを持つ PaaS の仕事(paas-v3 の仕様書に書く) |
| 権限の緩め方(利用者) | Spec の `profile: rootless_build`。`job` だけ |
| 指定できる鍵(提案) | PaaS の鍵だけ。利用者のコードが持つ Workload の鍵で、緩めた Pod を作れないようにする |
| 緩め方の実装(提案) | namespace は `baseline` のまま。その Pod にだけ `Localhost` の seccomp(AppArmor のあるノードは AppArmor も) |
| ノードの準備(提案) | `launchs-system` の DaemonSet がプロファイルを置き、`user.max_user_namespaces` を設定する。入れるかどうかは選べ、手順も書く |
| ビルドの結果(提案) | コンテナが `/dev/termination-log` に書いた文字列を、応答の `output` で返す(上限 4 KiB、中身は解釈しない)。PaaS は digest を書く |
| 非公開のイメージの pull(提案) | `concepts.md` の `image_pull_auth`(実装は後、となっている)を作る |
| 認証が要るイメージの pull(提案) | `image_pull_auth` を使う Pod は `imagePullPolicy: Always`。取り直すたびに鍵を確かめるため。鍵の無い Pod から守るのは Kubernetes 1.35 以降の機能(レビューで判明) |
| job からレジストリへの通信(提案) | Tenant はクラスタ内に出られないので、運用者が環境変数で許可する宛先(namespace とポート)を足せるようにする |

## 確かめたこと(2026-12-27、検証用の Talos。終わった後に元へ戻した)

- Talos の `user.max_user_namespaces` は全ノードで `0`。特権の DaemonSet から `11255` に書き換えられ、`/var/lib/kubelet/seccomp` にプロファイルを置けた。
- `baseline` の namespace で、同じ rootless BuildKit の job が、`RuntimeDefault` では失敗し(`operation not permitted`)、`Localhost` のプロファイルでは `RUN` を含むビルドと push を終えた。
- プロファイルは、moby の既定に `clone`、`clone3`、`unshare`、`mount`、`umount2`、`pivot_root`、`setns`、`sethostname`、`mount_setattr`、`open_tree`、`move_mount`、`fsopen`、`fsmount`、`fsconfig`、`keyctl` の許可を足したもの(実装で減らせるかを見る)。
- 上の試験のプロファイルは Docker の形式のままで、kubelet が capability の条件を読み飛ばし、`bpf` なども許していた(レビューで判明)。実装では OCI の形式に直して条件付きの規則を消し、ローカルの k3s で `RUN` を含むビルドを確かめた。直した版は Talos では未確認。
- クラスタ内の名前で push したイメージを、`localhost:30501`(NodePort)から digest と imagePullSecrets で pull できた。鍵なし(`imagePullPolicy: Always`)は失敗した。
- 確かめていないこと: Tenant の NetworkPolicy の下での動作、大きいイメージ、AppArmor のあるノード。

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `specs` に `profile` と `image_pull_auth`(暗号化)、`workloads` に `output` |
| runner | `profile` の検証と PaaS の鍵の確認、`image_pull_auth` の受け付けと digest の確認での利用、応答の `output` |
| reconciler | seccomp(AppArmor)の指定、imagePullSecrets の Secret、NetworkPolicy の追加の宛先 |
| watcher | 終わった job の終了メッセージを `output` に記録 |
| deploy | ノードの準備の DaemonSet |
| 文書 | `concepts.md`、`database.md`、`rbac.md`、`architecture.md`、`operations.md`、`openapi.yaml`、`api.http`、`memory.md` |

## 受け入れ条件

- [ ] (E2E)`rootless_build` の job で BuildKit が Dockerfile をビルドし、許可した宛先のレジストリに push できる
- [ ] (E2E)`output` の digest と `image_pull_auth` を使った Workload が `running` になる
- [ ] (E2E)`profile` の無い Pod には緩めた設定が付かず、Tenant の namespace は `baseline` のまま
- [ ] (E2E)許可していないクラスタ内の宛先には、今までどおり届かない
- [ ] (単体)Workload の鍵は `profile` を指定できない(403)。`long_running` の `profile` は 400
- [ ] (単体)`image_pull_auth` の値が、ログ、エラー、応答に出ない

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| `profile`: 知らない値、`long_running`、Workload の鍵 | 決めること | 単体 |
| Job の manifest: `profile` の有無で seccomp だけが変わる | 緩め方の実装 | 単体(golden) |
| `image_pull_auth`: 暗号化して保存、Secret の形、応答に出ない、認証の誤りは `image_not_found` | 非公開のイメージの pull | 単体、DB |
| `output`: 成功、失敗、空、4 KiB の端、UTF-8 でない値 | ビルドの結果 | 単体 |
| 追加の宛先: 無指定なら今と同じ manifest、指定の書き誤りは起動で止まる | job からレジストリへの通信 | 単体 |

## やらないこと

- レジストリ、認証、イメージの掃除、ビルド方法の扱い(PaaS)。
- job の順番の制御と共有の Volume(`15-pipeline.md`)。
- ビルドのキャッシュ。

## リスクと注意

- `rootless_build` の job では、任意のイメージが緩めた設定で動く。何を動かすかは PaaS が決める。
- gVisor の無いクラスタでは、user namespace を許す分、カーネルへの攻撃の面が広がる。
- ノードの準備の DaemonSet は特権を持つ。
- `localhost` の NodePort は、kube-proxy や CNI の構成で使えない環境がある。
