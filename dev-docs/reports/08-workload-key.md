# 段階 8: Workload の鍵の報告書

- 仕様書: `dev-docs/specs/08-workload-key.md`
- PR: 8a(権限、鍵の確認、回数の制限)は #27。8b(鍵を作る、渡す、使えなくする)は `reconciler/workload-key`
- 日付: 2026-12-23

## まとめ

8a では、`api_permissions` を受け付けて保存し、Workload の鍵での認証と権限の確認、回数の制限を入れた。8b では、reconciler が鍵を作って Workload に渡し、watcher が古い版の鍵を使えなくする。実際の鍵で呼ぶ確認は、8b の E2E で行った。

## 主な受け入れ条件と、確かめたテスト(8a)

| 確かめたこと | テスト |
|---|---|
| Workload の鍵で使える API が決めたものだけで、それぞれ正しい権限を確かめる | `TestAccess_WorkloadKeyRoutes` |
| 一覧は、読める name だけ(DB の cursor も含む) | `TestAccess_ListFiltered`、`TestPrincipal_ReadableNames`、`TestWorkloadRepository_ListNames` |
| 別の Tenant、無い Workload、許していない操作は 403 | `TestAuthService_Authorize`、`TestPrincipal_Allows` |
| 使えなくした、削除中、終わった job、ハッシュ違いは 401(DB は本物の PostgreSQL) | `TestAPIKeyRepository_Find`、`TestAuthService_AuthenticateWorkloadKey` |
| 鍵の形、同じ ID なら同じ鍵、出力に出ない | `TestCipher_APIToken`、`TestCipher_ParseAPIToken` |
| 回数の制限と回復、PaaS の鍵は制限しない、追尾は 5 本まで | `TestKeyLimiter_Allow`、`TestKeyLimiter_Follow`、`TestAccess_Limits`、`TestAccess_FollowLimit` |
| 権限の決まり、並び順の違いは同じ中身 | `TestSpec_APIPermissions`、`TestSpec_SamePermissions` |

## 主な受け入れ条件と、確かめたテスト(8b)

| 確かめたこと | テスト |
|---|---|
| Workload の中から、渡された鍵と URL で対象の台数を変えられる。権限の無い Workload からは API に届かず(インターネットには届く)、鍵も渡らない | E2E `TestAPIKey_FromInside` |
| 権限に無い操作、他の Workload、他の Tenant、デプロイ、作成、削除は 403。続けて呼ぶと 429 と `Retry-After`。PaaS の鍵は制限しない | E2E `TestAPIKey_Permissions` |
| 入れ替わった版の鍵は 401、巻き戻すと新しい鍵、削除すると 401 | E2E `TestAPIKey_Rotation` |
| 使える鍵は版ごとに1つ。リーダーが重なっても、同じ鍵を渡す。暗号化の鍵が変わったら、鍵を渡さず失敗にする | `TestAPIKeyRepository_Create`、`TestAPIKeyIssuer_Issue` |
| 今の版と反映の途中の鍵は、使えなくしない | `TestAPIKeyRepository_Revoke`、`TestAPIKeyStep_Run`、`TestClient_VersionRunning` |
| 鍵は Secret の参照で渡し、鍵が無いまま Pod を増やさない。job の片付けで鍵の Secret も消す | `TestAPIKeyManifest_Pod`、`TestClient_ApplyWorkloadAPIKey`、`TestClient_DeleteConfigAPIKey` |

自動の確認(8b): `task check` は通った。`task e2e` は、検証用の k3s で 1 回通した(282 秒)。その後で変えたのは、定数の名前と、8a の修正の取り込みだけ(CI でもう一度通す)。

## レビューの指摘と対応

8a の `/code-review`(medium)は 2 件。どちらも軽いもので、直した。

- 形だけ正しい偽の鍵でも、呼び出しのたびに DB へ問い合わせていた(回数の制限は認証の後)。鍵の値を先に確かめるようにした(`TestAuthService_AuthenticateWorkloadKey`)。
- `Cipher` を出力すると、Workload の鍵を作るための鍵が見える形だった(出力している所は無い)。秘密の値の型で持つようにした(`TestCipher_APIToken`)。

8b の `/code-review`(medium)は 2 件。どちらも直した。

- 巻き戻しと、古い鍵を使えなくする処理が重なると、今の版に戻った鍵を使えなくした。Workload の行をロックしてから確かめるようにした(`TestAPIKeyRepository_Revoke`)。
- `LAUNCHS_API_CIDRS` に広い範囲を書くと、塞いだはずのメタデータなどに届いた。メタデータを含む範囲と全部のアドレスは、起動時に断る(`TestAPIAccess_New`)。

## 確かめていないこと

- 暗号化の鍵を変えたときの動き(単体テストだけ)。
- 追尾が 5 分で切れること(時間がかかるので、テストしていない)。
- 壊して確かめる(ミューテーション)はしていない。
