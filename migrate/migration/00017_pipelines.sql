-- +goose Up

-- パイプライン(job を順番に実行する 1 回分)。定義は保存しない(dev-docs/database.md の pipelines)。
CREATE TABLE pipelines (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL CHECK (name ~ '^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$'),
    -- 作成からの時間の上限
    timeout_seconds integer NOT NULL CHECK (timeout_seconds >= 1),
    -- workspace を指定しなければ、両方 NULL
    workspace_size_gib integer CHECK (workspace_size_gib >= 1),
    workspace_path text,
    delete_requested_at timestamptz,
    -- ここから下の 3 つは watcher が書く。終わるまで NULL
    status text CHECK (status IN ('succeeded', 'failed')),
    reason text CHECK (reason IN ('step_failed', 'timeout')),
    finished_at timestamptz,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT pipelines_tenant_name_unique UNIQUE (tenant_id, name),
    CONSTRAINT pipelines_workspace_columns CHECK ((workspace_size_gib IS NULL) = (workspace_path IS NULL))
);

CREATE INDEX pipelines_tenant_created_idx ON pipelines (tenant_id, created_at, id);

-- step は job の Workload。外部キーに CASCADE を付けないのは、step が残っている間にパイプラインの行を消せないようにするため
-- (Tenant を消すときは、両方が同じ文の中で消えるので、断られない)
ALTER TABLE workloads ADD COLUMN pipeline_id uuid REFERENCES pipelines (id);
ALTER TABLE workloads ADD COLUMN step_index integer CHECK (step_index >= 0);
ALTER TABLE workloads ADD CONSTRAINT workloads_pipeline_columns
    CHECK ((pipeline_id IS NULL) = (step_index IS NULL) AND (pipeline_id IS NULL OR type = 'job'));
ALTER TABLE workloads ADD CONSTRAINT workloads_pipeline_step_unique UNIQUE (pipeline_id, step_index);
-- 前の step の失敗や時間切れで、実行しなかった step
ALTER TABLE workloads DROP CONSTRAINT workloads_status_check;
ALTER TABLE workloads ADD CONSTRAINT workloads_status_check
    CHECK (status IN ('progressing', 'running', 'degraded', 'stopped', 'succeeded', 'failed', 'skipped'));

-- workspace の Volume。NULL は利用者が作った Volume
ALTER TABLE volumes ADD COLUMN pipeline_id uuid REFERENCES pipelines (id);
CREATE INDEX volumes_pipeline_idx ON volumes (pipeline_id);

-- +goose Down
DELETE FROM volumes WHERE pipeline_id IS NOT NULL;
DELETE FROM workloads WHERE pipeline_id IS NOT NULL;
ALTER TABLE volumes DROP COLUMN pipeline_id;
ALTER TABLE workloads DROP CONSTRAINT workloads_status_check;
ALTER TABLE workloads ADD CONSTRAINT workloads_status_check
    CHECK (status IN ('progressing', 'running', 'degraded', 'stopped', 'succeeded', 'failed'));
ALTER TABLE workloads DROP CONSTRAINT workloads_pipeline_step_unique;
ALTER TABLE workloads DROP CONSTRAINT workloads_pipeline_columns;
ALTER TABLE workloads DROP COLUMN step_index;
ALTER TABLE workloads DROP COLUMN pipeline_id;
DROP TABLE pipelines;
