-- +goose Up

-- Spec の mounts。Volume をどの Workload が使っているかを探すために、specs から分ける(dev-docs/database.md)。
-- Volume は ID ではなく name で指す(同じ name で作り直した Volume に、巻き戻しでそのままつながるようにするため)。
CREATE TABLE spec_mounts (
    workload_id uuid NOT NULL,
    version integer NOT NULL,
    volume_name text NOT NULL,
    path text NOT NULL,
    read_only boolean NOT NULL,
    PRIMARY KEY (workload_id, version, path),
    FOREIGN KEY (workload_id, version) REFERENCES specs (workload_id, version) ON DELETE CASCADE
);

CREATE INDEX spec_mounts_volume_name_idx ON spec_mounts (volume_name);

-- +goose Down
DROP TABLE spec_mounts;
