---
name: phase-review
description: launchs の段階(dev-docs/plan.md)の終わりに、main に取り込む前のレビューをする。task check と E2E を通し、観点ごとのレビュー用 agent(review-conventions、review-design、review-security、review-tests)を並べて動かし、指摘を直してから PR を作る。段階の実装が終わったとき、または利用者が「レビューして」「PR を作って」と言ったときに使う。
---

# 段階の終わりのレビュー

`dev-docs/review.md` の「段階の終わり」の手順。PR を作る前に、必ずこの順で行う。

## 1. 前提を確かめる

- 今のブランチが main でないこと。コミットしていない変更が無いこと(`git status`)。
- 段階の仕様書(`dev-docs/specs/<番号>-<名前>.md`)があり、状態が「承認済み」であること。無ければ止めて、利用者に伝える。

## 2. 自動の確認を通す

```sh
task check    # lint、テストとカバレッジ、脆弱性、秘密の値
task e2e      # 検証用の k3s での E2E
```

失敗したら、直してコミットし、通るまで繰り返す。通る前に次へ進まない。

## 3. 観点ごとのレビュー

Agent ツールで、次の 4 つを**1つのメッセージで並べて**起動する(互いに待たないため)。それぞれに、比べる元(`main`)、仕様書のパス、段階の目的を渡す。

- `review-conventions`
- `review-design`
- `review-security`
- `review-tests`

続けて `/code-review` で、正しさのバグを見る(スキル `code-review` を呼ぶ)。

## 4. 指摘をまとめて直す

- 全部の指摘を重さ(必須 / 推奨 / 参考)で並べ、同じものはまとめる。
- 必須と推奨は直す。推奨を直さないときは、理由を PR に書く。指摘が間違いだと考えるときは、根拠を書いて残す。
- 直したら、2 の自動の確認を通し直す。直した量が多ければ、3 をもう一度行う。

## 5. PR を作る

- 利用者に、push と PR の作成をしてよいかを聞いてから行う。
- PR の本文は `.github/pull_request_template.md` に従い、仕様書へのリンク、受け入れ条件の結果、レビューの指摘と対応を書く。
- CI が通ったことを確かめて、利用者にマージを頼む。マージは Claude ではなく利用者が行う。

## 6. 後片付け

- 仕様書の状態を「完了(日付)」にする。決めたことを `dev-docs/memory.md` に、形の変化を `dev-docs/architecture.md` に書く(PR に含める)。
