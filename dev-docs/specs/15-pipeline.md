# 段階 15: パイプライン(job を順番に実行する)

- 状態: 承認済み(2026-12-27)
- ブランチ: `runner/pipeline`、続けて `reconciler/pipeline`
- 元の計画: なし(2026-12-26〜27 の利用者との相談)。段階 14 の後

## 目的

順番と step ごとの Spec を 1 回で渡すと、実行基盤が順に job を実行し、共有の Volume でファイルを渡せるようにする。

## 決めること

| 問い | 決めたこと |
|---|---|
| 持ち主(2026-12-27、利用者) | 定義は PaaS、実行は runtime。runtime は定義を保存せず、渡された 1 回分を実行する |
| 渡すもの(2026-12-27、利用者) | 実行順の step の Spec、秘密の値、全体の制限時間 |
| 順番(提案) | 一覧の順に 1 つずつ。並列と `needs` は後。専有の Volume を同時にマウントしないで済む |
| step の実体(提案) | `job` の Workload。名前は `<パイプラインの名前>-<step の名前>`(63 文字まで)。作成時に全部の行を作り、前が成功したら Job を始める |
| 状態(提案) | step は `pending`(順番待ち)と `skipped`(前の失敗で実行しない)を足す。パイプラインは `running`、`succeeded`、`failed`、`deleting` |
| 秘密の値(提案) | step の Spec の中だけに入れる。パイプライン全体に渡す秘密は作らない |
| 制限時間(提案) | 全体の `timeout_seconds` は作成からの時間。超えたら動いている job を止め、残りは `skipped`。step ごとの制限時間も効く |
| 共有の Volume(提案) | `workspace`(大きさとマウント先)。作成時に作り、終わったら消す。大きさは Tenant の上限に数える |
| 呼べる鍵(提案) | PaaS の鍵だけ |
| 後始末(提案) | 終わったパイプラインは、PaaS が削除するまで残る。削除は実行中なら中止 |

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `pipelines` の表、`workloads` に `pipeline_id` と順番 |
| runner | 作成、一覧、取得、削除の API。作成は、全 step の検証と保存を 1 つのトランザクションで行う |
| reconciler | 前の step が成功した job だけを始める。終わったら `workspace` を消す |
| watcher | `pending`、`skipped`、パイプラインの状態と制限時間の判断 |
| 文書 | `concepts.md`(「起動の順番は管理しない」を job について変える)、`database.md`、`architecture.md`、`openapi.yaml`、`api.http`、`memory.md` |

## 受け入れ条件

- [ ] (E2E)3 step が順に実行され、前の step が `workspace` に書いたファイルを次が読める
- [ ] (E2E)途中の step が失敗すると、後ろは実行されず `skipped`、全体は `failed`
- [ ] (E2E)全体の制限時間を超えると止まる
- [ ] (E2E)実行中の削除で、job と Volume が消える
- [ ] (E2E)終わった後に `workspace` の Volume が残らない
- [ ] (DB)1 つの step でも誤りがあれば、何も作らない。上限を超える場合も同じ
- [ ] (単体)ある step の秘密の値が、他の step の manifest に入らない

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 作成の検証: step が 0 件、多すぎる、名前の重複と長さ、`job` でない Spec | 決めること | 単体 |
| 同じ名前の同時の作成、上限の同時実行 | 決めること | DB |
| 次に始める step の判断: 前が実行中、成功、失敗、削除中 | 順番 | 単体 |
| 制限時間の 1 秒前とちょうど | 制限時間 | 単体(時計を渡す) |
| reconciler が途中で落ちても、同じ step を 2 回実行しない | 順番 | 単体 |
| Workload の鍵では呼べない | 呼べる鍵 | 単体 |

## やらないこと

- 定義の保存、並列の実行、条件付きの step、失敗時だけの step、step 単位のやり直し(`retries` は job のまま)。
- GitHub、タグ、通知(PaaS)。

## リスクと注意

- step の Workload は `job` の API からも見える。step を単独で削除できないようにする。
- 終わった job が指す Volume を消せるかを、実装の前に確かめる。
- 順番待ちの step も、Workload の数の上限に数える。
