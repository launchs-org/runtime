# 8. ブランチから PR まで

最終更新: 2026-12-24 20:42 JST

[← テストと検証](07-testing.md) | [目次](README.md) | [次: 環境と設定 →](09-environments.md)

- [流れ](#流れ)
- [ブランチ](#ブランチ)
- [コミット](#コミット)
- [git の hooks の中身](#git-の-hooks-の中身)
- [PR の出し方](#pr-の出し方)
- [CI](#ci)
- [レビューとマージ](#レビューとマージ)
- [Claude Code を使うとき](#claude-code-を使うとき)

## 流れ

1. 大きな機能(段階)なら、先に仕様書を書いて承認を受ける(`dev-docs/specs/template.md` から作る)。小さな直しなら要らない
2. ブランチを切る
3. 直して、テストを書く
4. コミットする(確認が自動で動く)
5. `task check` と `task e2e` を通す
6. push して PR を作る
7. CI とレビューを通す
8. メンテナーがマージする

## ブランチ

```sh
git switch main && git pull
git switch -c runner/list-filter
```

- 名前は `サービス名/機能名`。サービスに属さない仕組みや文書は `dev/機能名`。
- サービス全体ではなく、機能の単位で小さく切る。
- main には直接コミットも push もできない。

## コミット

1 行目は `種類: 何をしたか`。必要なら、空行の後に**なぜ**を書く。

```
fix: 反映の終わりぎわを時間切れにしない

古い版の Pod がまだ使えると、新しい版がそろっていても degraded になっていた。
```

| 種類 | 使うとき |
|---|---|
| `feat` | 機能を足す |
| `fix` | バグや、レビューの指摘を直す |
| `test` | テストだけ |
| `docs` | 文書だけ |
| `perf` | 速くする |

## git の hooks の中身

`task hooks:install` で有効になる(`.githooks/`)。

| hook | いつ | すること |
|---|---|---|
| `pre-commit` | コミットの前 | main の上なら断る。その後 `task check:commit` を動かす |
| `pre-merge-commit` | マージのコミットの前 | main の上なら断る |
| `pre-push` | push の前 | main への push を断る |

`task check:commit` の中身:

| 順 | 中身 | 使う道具 |
|---|---|---|
| 1 | Go の lint(層の依存、エラーの扱い、セキュリティなど) | golangci-lint(`.golangci.yml`) |
| 2 | このリポジトリだけの決まり(1 文字の名前、コメント、行数、テストの名前、足し忘れ、DB の列を書くサービス、文書のリンク切れ) | `tools/checks` |
| 3 | Dockerfile | hadolint |
| 4 | API の仕様書 | redocly |
| 5 | ステージしたものに秘密の値が無いか | gitleaks |
| 6 | テストとカバレッジ | go test |

PostgreSQL と道具は自動で用意されるので、Docker だけ起動しておく。**`--no-verify` で飛ばさない。** CI でも同じ確認が動く。

## PR の出し方

出す前に:

```sh
task check   # 上の全部に加えて、hooks のテスト、依存の脆弱性、履歴の秘密の値
task e2e
git push -u origin HEAD
gh pr create   # か GitHub の画面から
```

- 本文は、ひな形(`.github/pull_request_template.md`)を埋める。
- 直さなかった指摘は、理由を書く。
- 画面や API の動きが変わるなら、確かめた結果を書く。

出す前の自己確認:

- [ ] 仕様どおりで、頼まれていないものを足していない
- [ ] テストを書いた。バグなら、再現するテストがある
- [ ] 秘密の値が、ログ、エラー、応答に出ない
- [ ] API を変えたら `runner/docs/openapi.yaml` と `runner/docs/api.http` を直した
- [ ] 関数を足したら `task docs:code` で索引を作り直した
- [ ] 形が変わったら [architecture.md](../architecture.md)、決めたことは [memory.md](../memory.md) に書いた

全部の項目は [review.md](../review.md) にある。

## CI

`.github/workflows/ci.yml` が、PR と main への取り込みのたびに動く。両方が通らないとマージできない。

| 名前 | 中身 |
|---|---|
| lint、テスト、脆弱性、秘密の値 | `task check` |
| E2E とイメージの脆弱性 | イメージを 1 回だけビルドして `task image:scan`(trivy)にかけ、E2E を 3 つのクラスタに分けて同時に流した結果(`E2E(1/3)` など。分け方は `tools/e2e_shard.py`) |

落ちたら、`gh pr checks` で一覧、`gh run view <番号> --log-failed` で失敗した所のログを見る。E2E は、失敗すると、落ちた組の全サービスのログも出る。1 つの組だけを手元で流すには `E2E_TESTS="$(python3 tools/e2e_shard.py . 1 3)" task e2e`。先に `--- FAIL` を探すと早い。

## レビューとマージ

| 重さ | 例 | 扱い |
|---|---|---|
| 必須 | 設計との食い違い、秘密の値の漏れ、データが壊れる、テストの抜け | 直すまでマージしない |
| 推奨 | 規約からの小さな外れ | 直す。直さないなら理由を書く |
| 参考 | 好みの範囲 | 任せる |

マージはメンテナーが行う。

## Claude Code を使うとき

`.claude/settings.json` の hooks が、リポジトリを開くだけで効く。

| いつ | すること |
|---|---|
| コマンドの前 | 検証用でないクラスタの操作、main への変更、`--no-verify` などを断る |
| Go の編集の後 | 整形と lint。API を変えたのに文書がそのままなら知らせる |
| 始めと終わり | ブランチの状態を知らせる。`task check` を通していなければ続けさせる |

人の手作業にも同じ決まりがあるが、こちらの hooks が動くのは Claude Code の中だけ。
