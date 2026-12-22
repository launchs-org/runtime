#!/bin/sh
# 検証用の k3s のコンテナの中で、実行基盤を順に適用する(task k3s:apply)。Secret launchs-secrets は、先に作っておく。
# 使い方: apply.sh <Docker のネットワークの先頭2つ(172.28 か 172.30)>
# 順番の理由は dev-docs/specs/10-in-cluster.md の「分け方と順番」。
set -eu
network=$1
here=/platform/deploy/k3s
in_system="kubectl -n launchs-system"

# apply は、上書きを組み立てて適用する。アドレスを、スロットのネットワークのものにする
apply() {
  kubectl kustomize "$here/$1" | sed "s/172\.28\./$network./g" | kubectl apply -f -
}

# run_job <名前> <待つ秒数> は、Job を作り直して、終わるまで待つ。失敗したら、ログを出して止める(後のサービスを起動しない)
run_job() {
  $in_system delete job "$1" --ignore-not-found
  apply "$1"
  for attempt in $(seq "$2"); do
    state=$($in_system get job "$1" -o jsonpath='{range .status.conditions[?(@.status=="True")]}{.type} {end}')
    case " $state" in
      *" Complete "*) return 0 ;;
      *" Failed "*) break ;;
    esac
    sleep 1
  done
  echo "Job $1 が終わりませんでした(${attempt} 秒)" >&2
  $in_system describe pods -l "app.kubernetes.io/name=$1" >&2
  $in_system logs -l "app.kubernetes.io/name=$1" --tail=50 --prefix >&2
  return 1
}

# 前の版が動いていれば止め、Pod が消えるまで待つ(古い reconciler が、作り方の移行と取り合わないように)
for service in runner reconciler watcher; do
  if $in_system get deployment "$service" >/dev/null 2>&1; then
    $in_system scale deployment "$service" --replicas=0
    $in_system wait pod -l "app.kubernetes.io/name=$service" --for=delete --timeout=90s
  fi
done
run_job migrate 300
# 入れ替わらない Workload があると、deploy_timeout_seconds(最大 1 時間)まで待ってから次へ進むので、長く待つ。
# 短く打ち切ると、正常に進んでいても、サービスを止めたまま終わってしまう
run_job migrate-manifests 14400
apply services
# タグ(dev)と Secret の名前が同じなので、中身が変わっても Pod は作り直されない。止めていないものは、作り直させる
$in_system rollout restart deployment/logger daemonset/fluent-bit
for target in deployment/runner deployment/reconciler deployment/watcher deployment/logger daemonset/fluent-bit; do
  $in_system rollout status "$target" --timeout=240s
done
