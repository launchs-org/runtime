-- +goose Up

-- 永続化するデータの入れ物(dev-docs/database.md の volumes)。Workload とは独立している。
CREATE TABLE volumes (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    size_gib integer NOT NULL CHECK (size_gib >= 1),
    shared boolean NOT NULL,
    delete_requested_at timestamptz,
    -- watcher が書く。NULL はまだ一度も見ていない
    status text CHECK (status IN ('creating', 'ready', 'resizing')),
    reason text,
    -- watcher が書く、実際に使える容量。size_gib より小さい間は、API で resizing と返す
    observed_size_gib integer,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT volumes_tenant_name_unique UNIQUE (tenant_id, name)
);

CREATE INDEX volumes_tenant_created_idx ON volumes (tenant_id, created_at, id);

-- +goose Down
DROP TABLE volumes;
