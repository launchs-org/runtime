-- logger の受け取りの形にする(fluent-bit.yaml の lua フィルタ)。
-- 入力: kubernetes フィルタが付けた kubernetes.labels と pod_name、tail の cri が作った log と stream。
-- 出力: logger の POST /ingest の1件(dev-docs/specs/07-logs.md)。
-- ラベルのキーは、Kubernetes フィルタが元のまま(. や / を含む)入れるので、そのまま引く。

local MANAGED_BY = "app.kubernetes.io/managed-by"
local TENANT_ID = "launchs.org/tenant-id"
local WORKLOAD_ID = "launchs.org/workload-id"
local SPEC_VERSION = "launchs.org/spec-version"

-- shape は、実行基盤が作った Pod のログだけを残して、受け取りの形にする。
-- 他の Pod のログは、ここで捨てる(利用者でないものを logger に送らないため。logger も同じ確認をする)。
function shape(tag, timestamp, record)
  local kube = record["kubernetes"]
  if kube == nil then
    return -1, 0, 0
  end
  local labels = kube["labels"]
  if labels == nil or labels[MANAGED_BY] ~= "runner" then
    return -1, 0, 0
  end

  -- コンテナランタイムが付けた時刻。マイクロ秒まで(PostgreSQL の timestamptz の精度)
  local seconds = timestamp["sec"]
  local microseconds = math.floor(timestamp["nsec"] / 1000)
  local shaped = {
    time = os.date("!%Y-%m-%dT%H:%M:%S", seconds) .. string.format(".%06dZ", microseconds),
    stream = record["stream"],
    message = record["log"] or "",
    instance = kube["pod_name"],
    managed_by = labels[MANAGED_BY],
    tenant_id = labels[TENANT_ID],
    workload_id = labels[WORKLOAD_ID],
    spec_version = labels[SPEC_VERSION],
  }
  return 1, timestamp, shaped
end
