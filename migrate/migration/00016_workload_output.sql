-- +goose Up

-- job のコンテナが終わるときに /dev/termination-log に書いた文字列。watcher が、結果と一緒に書く。無ければ NULL。
ALTER TABLE workloads ADD COLUMN output text;

-- +goose Down
ALTER TABLE workloads DROP COLUMN output;
