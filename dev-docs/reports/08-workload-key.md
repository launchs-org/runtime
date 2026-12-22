# 段階 8: Workload の鍵の報告書

- 仕様書: `dev-docs/specs/08-workload-key.md`
- PR: 8a(権限、鍵の確認、回数の制限)。8b(鍵を作る、渡す、使えなくする)はまだ
- 日付: 2026-12-23

## まとめ

8a では、`api_permissions` を受け付けて保存し、Workload の鍵での認証と権限の確認、回数の制限を入れた。鍵を作って Workload に渡す側はまだ無いので、実際の鍵で呼ぶ確認は 8b の E2E で行う。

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

## レビューの指摘と対応

(PR のレビューの後に書く)

## 確かめていないこと

- 本物の鍵での呼び出し(8b の E2E で確かめる)。
- 追尾が 5 分で切れること(時間がかかるので、テストしていない)。
- 壊して確かめる(ミューテーション)はしていない。
