# 7. テストと検証

最終更新: 2026-12-22 18:48 JST

[← 変更の作り方](06-recipes.md) | [目次](README.md) | [次: ブランチから PR まで →](08-workflow.md)

- [どれを動かすか](#どれを動かすか)
- [単体テストと DB のテスト](#単体テストと-db-のテスト)
- [テストの書き方](#テストの書き方)
- [E2E テスト](#e2e-テスト)
- [検証環境](#検証環境)
- [手で確かめる](#手で確かめる)

## どれを動かすか

| 場面 | コマンド | 中身 |
|---|---|---|
| 直している途中 | 直したモジュールで `go test ./model` など | そのパッケージだけ |
| 一区切りついたら | `task test` | 全モジュールの vet、単体、DB のテスト、カバレッジ |
| コミットのとき | 自動で `task check:commit` | lint、秘密の値、テスト |
| PR の前 | `task check` と `task e2e` | 全部 |

## 単体テストと DB のテスト

```sh
task test                                        # 全部
cd watcher/src && go test ./model ./service      # DB を使わないもの
cd watcher/src && go test ./model -run Judge -v  # 名前で絞る
```

DB を使うテストには `//go:build dbtest` が付いていて、普通の `go test` では動かない。1 つのパッケージだけ動かすには:

```sh
task db:up
cd runner/src
TEST_DATABASE_URL='postgres://runner:runner@127.0.0.1:5433/runner?sslmode=disable' \
  go test -tags dbtest ./repository
```

- 本物の PostgreSQL を使い、テストごとに使い捨てのデータベースを作って消す。普段のデータには触れない。
- 接続先が無ければ、飛ばさずに**失敗**する。確かめていないことに気づくため。
- `model` と `service` のカバレッジは 80% 以上。下回ると `task test` が失敗する。

## テストの書き方

| 層 | 確かめ方 |
|---|---|
| `model` | そのまま呼ぶ。時刻は引数で渡す |
| `service` | 保存先や Kubernetes を、手書きの偽物(`fake`)にする |
| `controller` | `httptest` で HTTP を送る |
| `cluster` | manifest は `testdata/` の正解と比べ、操作は client-go の偽物を使う |
| `repository` | 本物の PostgreSQL(`testdb.Create(test)`) |

```go
// TestNewName_Rules は、名前の長さと形の決まりを確かめる。
func TestNewName_Rules(test *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"英小文字と数字なら通る", "web1", false},
		{"64 文字なら断る", strings.Repeat("a", 64), true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if _, err := NewName(testCase.input); (err != nil) != testCase.wantErr {
				test.Errorf("エラーの有無が %v のはずが %v でした", testCase.wantErr, err)
			}
		})
	}
}
```

- テストは「仕様どおりか」を確かめる。ケースは仕様書のテストケースの表から書く。
- バグを直すときは、先に、それを再現して失敗するテストを書く。
- モックのライブラリと、テストの `time.Sleep` での待ち合わせは使わない。
- 細かい場合分けは速いテストで行い、E2E は「つながっているか」と「Kubernetes でしか分からないこと」に絞る。

ケースの一覧と方針は [testing.md](../testing.md) にある。

## E2E テスト

```sh
task e2e        # 検証環境を立てて、全部を動かす。CI では全体で 20 分近くかかる
task e2e:run    # 立ててある環境で、テストだけを動かす
```

- `task e2e:run` は名前で絞れない。1 本だけ動かすときは、`Taskfile.yml` の `e2e:run` にある環境変数を設定し、`e2e/` で `go test -count=1 -run TestDeploy_PortChanges ./...` を実行する。
- コードを直したら、`task k3s:up` をもう一度実行してイメージを作り直す。`e2e:run` だけでは古いコードを確かめてしまう。
- テストごとに自分の Tenant を作るので、並べて動く。待つときは決まった秒数ではなく、`eventually` で条件を満たすまで確かめる。
- 始める前に、つなぐ先が検証用の k3s かを確かめる。違えば動かない。

## 検証環境

手元の Docker の中に、使い捨ての Kubernetes(k3s)と、すべてのサービスを立てる。本物のクラスタには触れない。

```sh
task k3s:up                                  # 起動。コードを直した後も、これで作り直す
task k3s:kubectl -- get pods -A              # クラスタを見る
task k3s:logs                                # サービスのログを見続ける
task k3s:down                                # 全部消す(DB のデータも)
```

| もの | 接続先 |
|---|---|
| API | `http://127.0.0.1:18080` |
| API の鍵(検証専用) | `e2e-paas-api-key-00000000000000000000` |
| logger | `http://127.0.0.1:18081` |
| Route の入口(Traefik) | `http://127.0.0.1:18084`(`Host` ヘッダーに Route の host を付ける) |
| PostgreSQL | `127.0.0.1:15433`(利用者、パスワード、DB 名とも `runner`) |
| Kubernetes の API | `127.0.0.1:16443`(kubeconfig は `.k3s/kubeconfig.host`) |

検証環境は 2 つまで同時に立てられる(作業ツリーを 2 つ使うとき)。`K3S_SLOT=1` を `task k3s:up`、`task e2e`、`task k3s:down` のどれにも付ける。スロット 1 のポートは、API が 18082、logger が 18083、Route の入口が 18085、PostgreSQL が 15434、Kubernetes が 16444。下の `docker compose` のコマンドには `K3S_PROJECT=launchs-k3s-1` も付ける。

実行基盤のサービスは、k3s の中の `launchs-system` namespace で動く(manifest は `deploy/`)。正しく起動すると、ログに migrate の「DB とクラスタの組み合わせを確かめました」と、reconciler と watcher の「リーダーになりました」が出る。

リーダーの交代を見たいときは、reconciler を 2 台にする。リーダーは 1 台だけになる。

```sh
task k3s:kubectl -- scale deployment/reconciler -n launchs-system --replicas=2
```

DB を見る:

```sh
HOST_UID=$(id -u) docker compose -f compose.yaml -f compose.k3s.yaml exec postgres \
  psql -U runner -d runner -c 'select name, status, reasons from workloads'
```

`task db:psql` は**普段の環境**の DB につながるので、間違えない。

## 手で確かめる

いちばん楽なのは、VS Code の REST Client で `runner/docs/api.http` を開き、上から送ること。curl なら:

```sh
API=http://127.0.0.1:18080/api/v1
AUTH='Authorization: Bearer e2e-paas-api-key-00000000000000000000'

# 1. Tenant を作る。応答の id を控える
curl -s -X POST "$API/tenants" -H "$AUTH" -H 'Content-Type: application/json' -d '{"name":"demo"}'
TENANT=<Tenant の id>

# 2. nginx を 1 台動かす。応答の id を控える
curl -s -X POST "$API/tenants/$TENANT/workloads" -H "$AUTH" -H 'Content-Type: application/json' -d '{
  "name": "web", "type": "long_running", "count": 1,
  "spec": {"image": "nginx:1.27-alpine", "ports": [{"name": "web", "port": 80, "protocol": "http"}]}
}'
WORKLOAD=<Workload の id>

# 3. progressing から running になるのを見る
curl -s "$API/workloads/$WORKLOAD" -H "$AUTH"

# 4. Kubernetes にできたものを見る
task k3s:kubectl -- get deploy,pod,svc -n "t-$TENANT"

# 5. 中身ごと消す
curl -s -X DELETE "$API/tenants/$TENANT" -H "$AUTH"
```
