-- Tenant(= namespace)。列を書くサービスは dev-docs/database.md の tenants の表のとおり。
-- runner が受け付けた内容を書き、状態(status、reason)は watcher が書き戻す。

-- +goose Up
CREATE TABLE tenants (
    id uuid PRIMARY KEY,
    -- 表示用。重複してよいので、一意にしない
    name text NOT NULL CHECK (name <> ''),
    -- ID から作る(t- + ID)。作った後は変えない
    namespace text NOT NULL UNIQUE,
    -- 作った時点の上限を保存する(既定値を後で変えても、作った Tenant の上限が変わらないようにするため)
    quota_cpu_millis integer NOT NULL CHECK (quota_cpu_millis >= 0),
    quota_memory_mib integer NOT NULL CHECK (quota_memory_mib >= 0),
    quota_ephemeral_storage_mib integer NOT NULL CHECK (quota_ephemeral_storage_mib >= 0),
    quota_volume_gib integer NOT NULL CHECK (quota_volume_gib >= 0),
    quota_workloads integer NOT NULL CHECK (quota_workloads >= 0),
    -- 削除を受け付けた時刻(runner)。NULL でなければ削除中
    delete_requested_at timestamptz,
    -- Kubernetes を見て判断した状態(watcher)。NULL はまだ一度も見ていない
    status text CHECK (status IN ('creating', 'ready')),
    reason text,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

-- 一覧は作った順に、(created_at, id) の続きから読む
CREATE INDEX tenants_created_at_id ON tenants (created_at, id);

-- +goose Down
DROP TABLE tenants;
