# 段階 4: job

- 状態: 承認済み(2026-12-22)
- ブランチ: `runner/job`(4a: API と DB)、続けて `reconciler/job`(4b: 実行、結果の記録、片付け)
- 元の計画: `dev-docs/plan.md` の段階 4

## 目的

1回実行して終わる Workload(`type: job`)を作れるようにする。DB のマイグレーションやバッチ処理に使い、成功か失敗か、終了コード、ログを後から調べられる。

## 決めること

`concepts.md` の「job」の節で決まっていることは、ここに写さない。

| 問い | 決めたこと |
|---|---|
| Pod を消すまでの時間(2026-12-22、利用者) | 結果を記録してから 30 秒後。すぐ終わる job のログを Fluent Bit が読めるようにするため。結果の API への反映は待たせない |
| `timeout_seconds` の対象(2026-12-22、利用者) | やり直し全部の合計(Job の `activeDeadlineSeconds`) |
| `ports`、`health_check`(2026-12-22、利用者) | `job` では 400 で断る |
| 2回実行しないこと | 実行を始めた後に Job が無くなっていたら(手で消されたなど)、作り直さずに `failed`(`job_failed`)にする。マイグレーションのような処理が、知らない間にもう一度動かないようにするため。始めたことは、列 `job_started_at`(reconciler が書く)に残す |
| 始める順番 | Job を `suspend: true` で作る → その UID を持ち主にして ConfigMap と Secret を作る → `job_started_at` を書く → `suspend: false`。途中で落ちても、続きから行ける |
| 実行中の Job の置き換え | しない(Job の Pod のひな形は変えられず、Spec も変わらない)。作り方の移行は段階 9 で扱う |
| やり直し | Job の `backoffLimit` = `retries`、`restartPolicy: Never`(やり直しごとに新しい Instance になり、ログと終了コードが残る)。間隔は Kubernetes の既定(10 秒から倍々) |
| 既定と上限 | `retries` 3(0 以上、`MAX_JOB_RETRIES` 10)、`timeout_seconds` 3600(1 以上、`MAX_JOB_TIMEOUT_SECONDS` 86400)。上限が既定より小さければ、省いたときは上限の値 |
| `job` で送れない項目 | `count`、`deploy_timeout_seconds`、`ports`、`health_check`(空の `[]`、`{}`、`null` は省略と同じ)。`long_running` で送れない項目は `retries`、`timeout_seconds`(今までどおり) |
| 成功と失敗の判断 | Job の条件 `Complete` なら `succeeded`、`Failed` なら `failed`。`InvalidImageName` と `CreateContainerConfigError` は、Job の条件を待たずに `failed`(判断の猶予は `long_running` と同じ)。`OOMKilled` はやり直す(条件を待つ) |
| 終了コード | 最後に終わった Instance のコンテナの終了コード。`succeeded` は 0。Instance が残っていなければ null(時間切れでは、Kubernetes が Pod を消すため) |
| `reasons` | 失敗の理由: 時間切れは `job_timeout`、やり直しの尽きは `job_failed`。あわせて Instance の理由(`oom_killed`、`image_pull_failed` など)を並べる。実行中も、分かる理由は入れる。始めてから 60 秒たっても Instance が1つも無ければ `create_failed`(Tenant の上限超過など。Event は読まない) |
| 記録した後 | 一度入れた `finished_at`、`exit_code`、`status` は変えない。reconciler は `finished_at` のある job を作らない |
| 数の上限 | 終わった job(`finished_at` がある)は数えない |
| 他の操作 | 台数の変更、Spec の送信、巻き戻し、再起動は 409 `not_supported_for_job`。削除は、実行中でも止めて消す |

## 作るもの

| 層 | 中身 |
|---|---|
| migrate | `00006`: `workloads.job_started_at` |
| runner(4a) | `type: job` の検証と保存、`retries`、`timeout_seconds`、上限の環境変数、応答の `exit_code` と `finished_at`、数の上限から終わった job を外す |
| reconciler(4b) | Job の manifest、始める順番、終わって 30 秒後の片付け、削除 |
| watcher(4b) | 結果の判断(model の純粋な関数、時計は引数)、記録、削除の完了 |
| 文書 | `openapi.yaml`、`api.http`、`database.md`、`concepts.md`(30 秒、2回実行しない)、`architecture.md`、`memory.md` |

API を受け付けるのに実行されない時間を作らないため、4a の PR では `type: job` を 400 のままにせず、4a と 4b を続けてマージする(公開前なので受け入れる)。

## 受け入れ条件

- [ ] (E2E)0 で終わる job は `succeeded`、`exit_code: 0`、`finished_at` が入る。その後で Job と Pod が消え、ログは取れる
- [ ] (E2E)1 で終わる job は `retries` 回やり直してから `failed`、`exit_code: 1`、`job_failed`
- [ ] (E2E)`timeout_seconds` を超える job は止められて `failed`(`job_timeout`)
- [ ] (単体)`InvalidImageName` は、やり直さずに `failed`(runner が digest に固定するので、API からは起こせない。E2E から単体に変えた)
- [ ] (E2E)実行中の job を削除すると、止まって消える
- [ ] (E2E)`job` への台数の変更、Spec の送信、巻き戻し、再起動は 409
- [ ] (E2E)終わった job は Workload の数の上限に数えない
- [ ] (E2E)env と秘密の値が job に届く
- [ ] (DB)終わった job を数えない。各サービスは自分の列だけを書く
- [ ] (単体)始めた後に Job が無ければ、作り直さずに `failed`
- [ ] `task check` と `task e2e` が通る

## テストケース

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 作成の検証: 送れない項目、範囲の端、既定値 | 決めること | 単体 |
| 数の上限: 実行中は数え、終わった job は数えない。同時の作成 | `database.md` | DB |
| 4つの操作は 409 | `concepts.md` | 単体、E2E |
| manifest: `suspend`、`backoffLimit`、`activeDeadlineSeconds`、`restartPolicy`、隔離の設定は `long_running` と同じ | 決めること、`concepts.md` | 単体(golden) |
| 始める順番の途中で落ちた所から続ける。`job_started_at` があって Job が無ければ作らない。`finished_at` があれば作らない | 決めること | 単体 |
| 片付け: 30 秒の 1 秒前とちょうど | 決めること | 単体(時計を渡す) |
| 判断: 成功、尽きて失敗、時間切れ、待っても直らない理由、Job が消えた、記録済みは変えない、60 秒の端 | 決めること | 単体(時計を渡す) |
| 削除中の行は、Job も Instance も無くなってから消す | `database.md` | 単体 |

## やらないこと

- 定期実行、実行中の job の一時停止、Volume のマウント(段階 5)、終わった job の自動削除(PaaS が消すまで残る)。

## リスクと注意

- 終わった job の行と版ごとの設定は、PaaS が消すまで残る(設定は Job を消せば一緒に消える)。
- Tenant の上限を超える job は、Instance が作れないまま時間切れまで待つ。
- 通信の制限の E2E(`plan.md` は job で確かめる想定)は、段階 2 の形のままにする。
