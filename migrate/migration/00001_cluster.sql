-- DB とクラスタの取り違えを防ぐための記録(dev-docs/database.md の cluster)。

-- +goose Up
CREATE TABLE cluster (
    -- 1行だけのテーブルにするため、ID は常に 1
    id smallint PRIMARY KEY CHECK (id = 1),
    -- kube-system の namespace の UID
    cluster_uid text NOT NULL CHECK (cluster_uid <> ''),
    recorded_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE cluster;
