# テストとレビューの報告書

段階ごとに、何をどう確かめ、何が見つかり、どう直し、何をまだ確かめていないかを残す。テストの方針と、これから書くテストケースは `dev-docs/testing.md`、進め方は `dev-docs/review.md` にある。ここは、実際に行った結果の記録。

| 報告書 | 内容 | 状態 |
|---|---|---|
| `dev-docs/reports/02-workload.md` | 段階 1 と 2(Tenant、Workload) | 完了(PR #8、#9、#10) |
| `dev-docs/reports/03-deploy.md` | 段階 3(デプロイ、巻き戻し) | 完了(PR #11、#13) |
| `dev-docs/reports/04-job.md` | 段階 4(job) | 完了 |
| `dev-docs/reports/05-volume.md` | 段階 5(Volume) | 完了 |
| `dev-docs/reports/07-logs.md` | 段階 7(ログ) | 完了(PR #15、#16、#17) |
| `dev-docs/reports/09-reconcile-rest.md` | 段階 9(片付け、作り方の移行、watch) | 完了 |
| `dev-docs/reports/10-in-cluster.md` | 段階 10(クラスタの中で動かす) | 完了 |
| `dev-docs/reports/11-talos.md` | 検証用の Talos での確認 | 完了 |
| `dev-docs/reports/11-history.md` | 段階 11(履歴) | 完了 |
| `dev-docs/reports/tests.md` | テストの一覧(`task test:list` で作り直す) | 自動で作る |

段階 0 の記録は、この形では残していない。PR #1 から #6 の本文にある。

## 確かめ方の種類

| 種類 | 何を確かめるか | いつ動くか |
|---|---|---|
| 単体テスト | 値の決まり、判断、manifest の形。偽の Kubernetes やレジストリを使う | `task test`、コミットの前、CI |
| DB のテスト | 本物の PostgreSQL での、制約、ロック、同時の要求、列を書くサービスの決まり | `task test`、コミットの前、CI |
| E2E | 本物の k3s で、API を呼んだ結果が本当に動くか | `task e2e`、CI |
| lint と決まりの確認 | golangci-lint、`tools/checks`、hadolint、redocly | 編集の後、コミットの前、CI |
| 脆弱性と秘密の値 | govulncheck、trivy(イメージ)、gitleaks | `task check`、CI |
| 壊して確かめる(ミューテーション) | 実装をわざと壊し、テストが落ちるかを見る。落ちなければテストの穴 | 実装のときと、敵対的レビュー |
| 敵対的レビュー | 間違っていると仮定して、別の複製と使い捨ての k3s の中で実際に攻撃する | 壊れると危ない所の PR |
| `/code-review` | 正しさのバグを、差分を読んで探す | コードの PR ごと |
| 4 観点のレビュー | 規約、設計、セキュリティ、テストの抜け | 利用者が頼んだとき |

## 今の数(2026-12-22、main に PR #15 まで)

- Go のテストの関数: 548 本(うち E2E 44 本、本物の PostgreSQL を使うもの 90 本)。
- 品質の仕組みのテスト(Python): 45 本。

## 今も残っている、確かめていないこと

段階の報告書の「確かめていないこと」のうち、公開の前に片付けるもの。

| 何が | なぜ問題か | いつ |
|---|---|---|
| k3s 標準の NetworkPolicy の穴(起動直後の約 1 秒) | API サーバーや実行基盤の DB に届く。コードでは直せない | CNI を決めるとき(利用者の判断待ち) |
| 隔離したランタイム(gVisor など)での動作 | manifest に入ることだけを確かめた。実際には動かしていない | 動かせる環境ができたとき |
| メタデータ(`169.254.169.254`)への通信の遮断 | 検証用の環境に応える相手が無く、設定の中身しか確かめられない | クラウドで動かすとき |
