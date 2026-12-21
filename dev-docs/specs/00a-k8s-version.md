# 段階 0 の残り(1): Kubernetes のバージョンの確認

- 状態: 承認済み(2026-12-21)
- ブランチ: `migrate/k8s-version-check`
- 元の計画: `dev-docs/plan.md` の段階 0(2026-12-21 に追加した項目)。残りの監視は `dev-docs/specs/00b-observability.md`

## 目的

migrate が起動時に Kubernetes のバージョンを確かめ、動かせる範囲(1.32 から 1.35)の外なら失敗して、他のサービスを起動させない。Kubernetes が消した古い API を使って、途中で動かなくなるのを防ぐ(`dev-docs/architecture.md` の「Kubernetes のバージョン」)。

## 決めること

| 問い | 決めたこと |
|---|---|
| 範囲 | 最初は 1.32 から 1.35(`dev-docs/architecture.md`)。範囲は migrate の model にコードで持つ |
| どこで確かめるか | migrate の手順の最初。範囲の外なら、DB のマイグレーションにも、クラスタの記録にも触れずに失敗する(外れたクラスタに何も書かないため) |
| バージョンの読み方 | `/version` の `gitVersion`(`v1.34.1+k3s1` の形)から、メジャーとマイナーを取る。`major` と `minor` の項目は、`34+` のように数字でない文字が付くことがあるので使わない |
| 権限 | `/version` は認証済みなら誰でも読める(`system:discovery`)ので、権限を足さない(`dev-docs/rbac.md`) |
| 範囲を環境変数で変えられるか | 変えられない。範囲は実行基盤のバージョンごとにコードで決める(`dev-docs/architecture.md`) |

## 作るもの

| 層 | ファイル | 中身 |
|---|---|---|
| model | migrate/src/model の kubernetes_version.go(新規) | `KubernetesVersion`(メジャーとマイナー)。`NewKubernetesVersion(gitVersion)` で読み、`ErrInvalidKubernetesVersion`。`CheckSupported()` で範囲を確かめ、外なら `ErrUnsupportedKubernetesVersion` |
| service | `migrate/src/service/migrate.go` | `VersionReader` interface を足し、`Run` の最初で確かめる |
| cluster | migrate/src/cluster の version.go(新規) | `/version` を読んで `gitVersion` を返す |
| wire | `migrate/src/wire.go` | 組み立てに足す |
| ドキュメント | `architecture.md`、`memory.md`、`00-foundation.md`(`testing.md` には、すでに同じ項目がある) | 起動の順番に「バージョンの確認」を足す。段階 0 の表の「まだ」を「作った」にする |

## 受け入れ条件

- [x] (E2E)検証用の k3s(v1.34.1)で migrate が成功する(範囲の中)
- [x] (単体テスト)Kubernetes のバージョンが範囲の外なら migrate が失敗し、マイグレーションとクラスタの記録を呼ばない
- [x] (単体テスト)範囲の境目(1.31 と 1.36 は断る、1.32 と 1.35 は通る)
- [x] `task check` と `task e2e` が通る

## テストケース

### model

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| `v1.34.1+k3s1`、`v1.32.0`、`v1.35.9-eks-abc` を読める(マイナーは 34、32、35) | 決めること「バージョンの読み方」 | 単体 |
| `1.34.1`(先頭の `v` なし)、空、`v1`、`vx.y.z`、`v1.x.0` は `ErrInvalidKubernetesVersion` | 同上 | 単体 |
| 1.31 は `ErrUnsupportedKubernetesVersion`、1.32 と 1.35 は通る、1.36 は断る | 範囲(1.32 から 1.35) | 単体 |
| メジャーが 1 でなければ(`v2.0.0`、`v0.33.0`)断る | 範囲。マイナーだけ見ると 2.33 が通るため | 単体 |
| エラーの文に、読めなかった値と範囲が入る | 利用者が原因を見分けられる(`conventions.md` のエラー) | 単体 |

### service(migrate)

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| 範囲の中なら、バージョンの確認 → マイグレーション → ID の取得 → 記録 → 確認の順に行う | 決めること「どこで確かめるか」 | 単体(fake が呼ばれた順を記録) |
| 範囲の外なら失敗し、マイグレーションとクラスタの記録は呼ばれない | 同上。受け入れ条件 | 単体 |
| バージョンが読めない(`/version` の失敗、形が違う)なら失敗し、同じく何も呼ばれない | 同上 | 単体 |
| 既存の「マイグレーションに失敗したらクラスタには触れない」「クラスタが違えばエラー」が変わらない | 起動の順番(`architecture.md`) | 単体 |

### cluster

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| `/version` の `gitVersion` を返す | 決めること「バージョンの読み方」 | 単体(client-go の偽の Discovery) |
| `/version` が失敗したらエラー(何をしていたかを前に付ける) | `conventions.md` のエラー | 単体 |

### E2E

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| k3s v1.34.1 で migrate が成功し、他のサービスが起動する(既存の E2E がそのまま通る) | 受け入れ条件 | E2E |

範囲の外のクラスタでの失敗は、検証用に別の版の k3s を立てると遅くなるので、E2E では確かめない(単体で確かめる)。

## やらないこと

- 範囲の外でも動かす指定(強制するフラグ)。
- 実行基盤が使う API の版の個別の確認(Deployment や Ingress の API が在るか)。範囲で代える。
- Kubernetes を上げる手順の自動化(`dev-docs/operations.md` に手順がある)。

## リスクと注意

- 範囲を決めるのは、実行基盤を上げるときの仕事。k3s のイメージ(`compose.k3s.yaml`)を上げるときは、範囲の中かを確かめる。
- マネージドの Kubernetes は `gitVersion` に `-eks-...` や `-gke.100` が付く。マイナーだけを読み、後ろは見ない。
