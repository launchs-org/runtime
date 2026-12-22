-- +goose Up

-- host の排他制約(uuid と text を gist の索引に入れる)に要る。PostgreSQL 13 からは、DB の所有者なら入れられる。
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- クラスタの外からの HTTP の入口(dev-docs/database.md の routes)。
CREATE TABLE routes (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    host text NOT NULL CHECK (host = lower(host)),
    path text NOT NULL CHECK (path LIKE '/%'),
    -- Route が向いている Workload の行を消せないようにする安全網。API の 409 は runner が先に確かめる
    workload_id uuid NOT NULL REFERENCES workloads (id),
    port text NOT NULL,
    -- 向け先を変えるたびに 1 増やす。observed_generation(watcher)と違う間は、API で creating と返す
    generation bigint NOT NULL,
    delete_requested_at timestamptz,
    -- watcher が書く。NULL はまだ一度も見ていない
    status text CHECK (status IN ('creating', 'ready')),
    reason text,
    observed_generation bigint,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT routes_host_path_unique UNIQUE (host, path),
    -- 1つの host は、1つの Tenant だけが使える
    CONSTRAINT routes_host_tenant_exclusive EXCLUDE USING gist (host WITH =, tenant_id WITH <>)
);

CREATE INDEX routes_tenant_created_idx ON routes (tenant_id, created_at, id);
CREATE INDEX routes_workload_idx ON routes (workload_id);

-- +goose Down
DROP TABLE routes;
DROP EXTENSION IF EXISTS btree_gist;
