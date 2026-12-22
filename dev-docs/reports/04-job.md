# 段階 4: job の報告書

- 仕様書: `dev-docs/specs/04-job.md`
- PR: #18(4a: API と DB)、4b(実行、結果の記録、片付け)
- 日付: 2026-12-22

## まとめ

job を作って実行し、成功か失敗か、終了コード、ログを後から調べられるようにした。レビューで、削除との競合で平文を持つ Secret が残る場合など 4 件が見つかり、直した。

## 自動の確認

| 確認 | 結果 |
|---|---|
| `task check` | 成功 |
| `task e2e` | 手元で 1 回成功(レビューの修正の前のコード)。修正後は CI |

## 受け入れ条件と、確かめたテスト

| 確かめたこと | テスト |
|---|---|
| 成功の記録、env と秘密の値が届く、Job と Pod が消えてもログが取れる、終わった job を数えない、4 つの操作は 409 | `TestJob_Succeeds` |
| やり直してから `failed`、終了コード、やり直しごとのログ | `TestJob_Fails` |
| 時間切れ、実行中の削除 | `TestJob_TimeoutAndDelete` |
| 始めた後に Job が無ければ作り直さない、始める順番と途中からの再開 | `TestClient_ApplyJob`、`TestClient_ApplyJobGuards`、`TestJobObservation_Judge` |
| 30 秒の片付けの端 | `TestJobRecord_Action` |
| 始めた記録と結果の記録(本物の PostgreSQL) | `TestWorkloadRepository_Jobs`(reconciler、watcher) |

## レビューの指摘と対応

`/code-review` は、4a が `low`(指摘なし)、4b が `medium`。

| 指摘 | 対応 |
|---|---|
| 作った直後の job を削除すると、行の無い Job と Secret が残り、同じ名前の job が動かない | Job を作る直前に行を確かめ、始める直前に消されていたら Job を消す |
| job の Pod は終わると必ず `Failed` なので、gVisor などでメモリ不足が理由に出ない | 作り直さない Pod は、`Failed` でも 137 をメモリ不足とみなす |
| 時間切れで、実行中に出ていた理由が消え、前の回の終了コードが返る | 理由を引き継ぎ、時間切れの終了コードは null |
| 作り直した Job が、古い Job の持ち物の ConfigMap を「作ってある」とみなし、後で消される | 動かす前に、消してから作り直す |

## 確かめていないこと

- 削除との競合は単体テストの偽物で確かめただけで、本物の環境では起こしていない。行を確かめてから Job を作るまでの間に消えると、止まった Job が残りうる(始める直前の確認で消す)。
- `InvalidImageName` は API から起こせないので、単体テストだけ。
- gVisor でのメモリ不足の報告。
- 終わった job がたくさん残ったときの負荷(reconciler は起動のたびに 1 件ずつ確かめる)。
- 壊して確かめる(ミューテーション)はしていない。
