-- +goose Up

-- Workload の鍵(dev-docs/database.md の workload_api_keys)。鍵そのものは持たず、ハッシュだけを持つ。
CREATE TABLE workload_api_keys (
    -- 鍵の文字列の中に入れて、探すのに使う
    id uuid PRIMARY KEY,
    workload_id uuid NOT NULL REFERENCES workloads (id) ON DELETE CASCADE,
    spec_version integer NOT NULL,
    token_hash bytea NOT NULL,
    created_at timestamptz NOT NULL,
    -- watcher が書く。NULL でなければ使えない
    revoked_at timestamptz,
    FOREIGN KEY (workload_id, spec_version) REFERENCES specs (workload_id, version) ON DELETE CASCADE
);

-- 使える鍵は、Workload と版の組ごとに1つ。reconciler のリーダーが重なっても、2つできないようにする。
CREATE UNIQUE INDEX workload_api_keys_active_idx ON workload_api_keys (workload_id, spec_version) WHERE revoked_at IS NULL;

-- +goose Down
DROP TABLE workload_api_keys;
