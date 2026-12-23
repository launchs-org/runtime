# 10. 本番に出す

最終更新: 2026-12-23 14:22 JST

[← 環境と設定](09-environments.md) | [目次](README.md) | [次: 困ったとき →](11-troubleshooting.md)

> **今は、本番に出せる状態ではない。** イメージをレジストリに送る仕組みも、自動のデプロイも、本番のクラスタに合わせた設定もまだ無い。この文書は、決まっている手順と、足りないものを分けて書く。`compose.yaml` は手元の開発用で、本番に使わない。

- [足りないもの](#足りないもの)
- [クラスタに要るもの](#クラスタに要るもの)
- [本番の設定](#本番の設定)
- [出す順番](#出す順番)
- [新しい版に上げる](#新しい版に上げる)
- [問題が起きて戻すとき](#問題が起きて戻すとき)
- [出した後に見るもの](#出した後に見るもの)

## 足りないもの

| もの | 状態 |
|---|---|
| 本番の上書き(`deploy/base` に重ねるもの) | 無い。検証用の `deploy/k3s` を手本に作る。PaaS から runner への通信の許可も、ここに書く |
| イメージの置き場所、タグの付け方、送る仕組み | 決まっていない |
| 自動のデプロイ(CD)と、出す承認の流れ | 決まっていない |
| 起動直後の約 1 秒、通信の制限が効かない CNI の問題 | どの CNI を使うかが決まっていない([operations.md](../operations.md)) |
| 暗号化の鍵の入れ替え | 無い。鍵を失うと、保存した秘密の値は読めない |

決まったら、この表から消して、下の手順を具体にする。

## クラスタに要るもの

[operations.md](../operations.md) の「クラスタに求めること」を、出す前にすべて確かめる。主なもの:

- Kubernetes 1.32 から 1.36(範囲の外なら migrate が止める)
- 通信の制限(NetworkPolicy)が、Pod の起動の前に効く CNI
- gVisor などの RuntimeClass
- Ingress コントローラー(TLS はその手前で終わらせる)
- バックアップを取っている PostgreSQL(開発では 17 を使っている)。`max_connections` は 250 以上([operations.md](../operations.md) の「DB の接続の数」)

## 本番の設定

変数の全部は [環境と設定](09-environments.md#環境変数)にある。本番で特に気を付けるもの:

| 名前 | 本番での注意 |
|---|---|
| `PAAS_API_KEY` | 開発用の値を使わない。`openssl rand -hex 32` などで作る |
| `SECRET_ENCRYPTION_KEY` | runner と reconciler で同じ値。**別の安全な場所にも控える** |
| `DATABASE_URL` | `sslmode=disable` を使わない |
| `LAUNCHS_API_URL` / `LAUNCHS_API_NAMESPACE` | `http://runner.launchs-system.svc:8080` と `launchs-system`。`LAUNCHS_API_CIDRS` は、runner をクラスタの外に置くときだけ使う |
| `CLUSTER_DOMAIN` | runner。クラスタの DNS のドメインが `cluster.local` でないときだけ。Pod の `/etc/resolv.conf` の `search` で分かる |
| `EGRESS_BLOCKED_CIDRS` | そのクラスタの Pod、Service、ノードの範囲を全部入れる。抜けると、利用者のコンテナから内部に届く |
| `LOGGER_INGEST_KEY` | logger と Fluent Bit で同じ値。違うと、**ログが捨てられ続ける**。入れ替えの順番は [operations.md](../operations.md) |
| `RUNTIME_CLASS_NAME` | 必ず設定する。空だと警告だけで、隔離されずに動く |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | 同じノードの Agent か `https://` |

秘密の値は、イメージにも Git にも入れない。runner は認証はあるが、インターネットに直接公開しない。

## 出す順番

manifest は `deploy/base` にある。`deploy/k3s` と同じ形で、イメージ(digest)、設定の ConfigMap、PaaS からの通信の許可を重ねる。秘密の値は、Secret `launchs-secrets`(キーは `DATABASE_URL`、`PAAS_API_KEY`、`SECRET_ENCRYPTION_KEY`、`LOGGER_INGEST_KEY`)を先に作っておく。適用の順番は `deploy/k3s/apply.sh` が見本になる。

1. main の CI が通ったコミットから、サービスごとのイメージを作る。Dockerfile の中でもテストが動く

   ```sh
   docker build -f runner/Dockerfile -t <レジストリ>/launchs-runner:<コミットの ID> .
   ```

   ビルドの基準はリポジトリの根。ほかのサービスも同じ。
2. イメージの脆弱性を確かめ(CI の `task image:scan` と同じ trivy)、レジストリに送る。使うときは digest で指定する
3. PostgreSQL のバックアップを取り、`system`(Namespace、権限、通信の制限)を適用する
4. **`migrate` を 1 回動かし、成功を待つ。** 失敗したら、ここで止める
5. `reconciler` のイメージの `migrate-manifests` を 1 回動かし、成功を待つ(最初の導入では、することが無いのですぐ終わる)
6. `logger`、`runner`、`reconciler`、`watcher` を出す。複数台でもよい(`services` の適用。Fluent Bit も一緒に入る)
7. [出した後に見るもの](#出した後に見るもの)を確かめる

## 新しい版に上げる

- 先に `runner`、`reconciler`、`watcher` を止める。後の順番は最初と同じ(`migrate` → `migrate-manifests` → ほか)。手順は [operations.md](../operations.md)。
- Pod の作り方(manifest)が変わる版では、利用者の Workload がローリング更新になることがある。PR に書いてあるかを確かめる。
- Kubernetes を上げるときは、先に実行基盤を対応する版にする(手順は [operations.md](../operations.md))。

## 問題が起きて戻すとき

- **マイグレーションが無い版**なら、前のイメージに戻す。
- **マイグレーションがある版**では、前のイメージが新しいテーブルで動くとは限らない。自動で戻す仕組みは無いので、直した新しい版を出す方を先に考える。SQL の `Down` は手で使うもので、列を消せばデータも消える。
- **DB を古いバックアップに戻すのは最後の手段。** DB が正なので、戻した後のずれは、クラスタの側が DB に合わせられる。段階 9 の後は、バックアップより後に作ったものがクラスタから消える。
- 秘密の値を平文で送ってしまったときは、[operations.md](../operations.md) に手順がある。

## 出した後に見るもの

- runner の `/healthz` が `200`
- reconciler と watcher のリーダー(`launchs.leader.active`)が、それぞれちょうど 1 台
- reconciler と watcher のログに、失敗が続いていない
- `degraded` の Workload が増えていない
- 試しの Tenant と Workload を作り、`running` になり、消せる
