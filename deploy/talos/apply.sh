#!/bin/sh
# 検証用の Talos に、実行基盤をビルドして入れる(task talos:up)。何度実行してもよい(更新にもなる)。
# 接続先を取り違えないよう、context は必ず名指しする
set -eu
cd "$(dirname "$0")/../.."
export KUBECTL="kubectl --context admin@home-cluster"
registry=localhost:30500
services="migrate runner reconciler watcher logger"

# 新しく作るときの秘密の値。先に全部を作り、作れなければここで止まる(空の値の Secret を残すと、やり直しても直らないため)
database_password=$(openssl rand -hex 24)
paas_api_key=$(openssl rand -hex 24)
ingest_key=$(openssl rand -hex 24)
encryption_key=$(openssl rand -base64 32)

# create_secret <namespace> <名前> は、標準入力の「名前=値」から Secret を作る。すでにあれば変えない(DB と暗号化した値を読めなくしないため)。
# 値は標準入力で渡す(コマンドの引数に書くと、プロセスの一覧から見える)
create_secret() {
  if $KUBECTL -n "$1" get secret "$2" >/dev/null 2>&1; then
    cat >/dev/null
    return 0
  fi
  $KUBECTL -n "$1" create secret generic "$2" --from-env-file=/dev/stdin
}

echo "== 実行基盤の外に要るもの(レジストリ、DB、Ingress コントローラー)"
$KUBECTL apply -f - <<'NAMESPACE'
{"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "launchs-infra"}}
NAMESPACE
echo "password=$database_password" | create_secret launchs-infra postgres
# 差し込みを外す規則が効く前に Pod を作ると、断られて、やり直しの間隔がどんどん空くので、効くのを確かめてから残りを作る
$KUBECTL apply -f deploy/talos/infra/no-injection.yaml
for attempt in $(seq 60); do
  label=$($KUBECTL -n launchs-infra run probe --image=launchs.invalid/probe --dry-run=server -o jsonpath='{.metadata.labels.admission\.datadoghq\.com/enabled}' 2>/dev/null) || label="" # 規則が効く前は、断られて失敗する
  [ "$label" = false ] && break
  [ "$attempt" -lt 60 ] || { echo "差し込みを外す規則が効きません" >&2; exit 1; }
  sleep 1
done
$KUBECTL apply -k deploy/talos/infra
$KUBECTL -n launchs-infra rollout status deployment/registry --timeout=300s
$KUBECTL -n launchs-infra rollout status statefulset/postgres --timeout=300s
$KUBECTL -n launchs-ingress rollout status deployment/traefik --timeout=300s

echo "== イメージ"
# shellcheck disable=SC2086 # サービスの名前は、空白で分けて渡す
docker compose -p launchs-talos -f compose.yaml build $services
# docker は、localhost のレジストリにだけ TLS なしでつなぐので、同じ番号のポートを手元に開ける
$KUBECTL -n launchs-infra port-forward service/registry 30500:5000 >/dev/null &
forward=$!
trap 'kill $forward 2>/dev/null || true' EXIT
curl -s -o /dev/null --retry 30 --retry-delay 1 --retry-all-errors --fail "http://$registry/v2/"
edit=""
for service in $services; do
  docker tag "launchs-talos-$service" "$registry/launchs/$service:dev"
  docker push -q "$registry/launchs/$service:dev" >/dev/null
  image=$(docker image inspect "$registry/launchs/$service:dev" --format '{{range .RepoDigests}}{{println .}}{{end}}' | grep "^$registry/launchs/$service@" | tail -n 1)
  [ -n "$image" ] || { echo "$service の digest が分かりません" >&2; exit 1; }
  echo "$image"
  edit="$edit;s#launchs\\.invalid/$service\$#$image#"
done

echo "== 実行基盤"
$KUBECTL apply -k deploy/talos/system
# rootless_build のためのノードの準備(Talos は user namespace が無効なので、ここで有効になる)
$KUBECTL apply -k deploy/base/node-setup
$KUBECTL -n launchs-system rollout status daemonset/node-setup --timeout=240s
# パイプにすると、読めなかったときに空のまま進むので、分けて確かめる
encoded=$($KUBECTL -n launchs-infra get secret postgres -o jsonpath='{.data.password}')
password=$(printf '%s' "$encoded" | base64 -d)
[ -n "$password" ] || { echo "DB のパスワードを読めません" >&2; exit 1; }
{
  echo "DATABASE_URL=postgres://runner:$password@postgres.launchs-infra.svc:5432/runner?sslmode=disable"
  echo "PAAS_API_KEY=$paas_api_key"
  echo "SECRET_ENCRYPTION_KEY=$encryption_key"
  echo "LOGGER_INGEST_KEY=$ingest_key"
} | create_secret launchs-system launchs-secrets
sh deploy/apply.sh deploy/talos "${edit#;}"
