-- 反映が終わった generation(段階 3b)。列を書くサービスは dev-docs/database.md の workloads の表のとおり(watcher)。

-- +goose Up
-- 全台そろって running か stopped にしたときの generation(watcher)。
-- generation と違えば反映の途中、同じなら反映が終わった後。degraded の行でも、どちらかが DB だけで決まるようにするため。
-- NULL は、まだ一度も反映が終わったのを見ていない(反映の途中として扱う)。
ALTER TABLE workloads ADD COLUMN settled_generation bigint;

-- +goose Down
ALTER TABLE workloads DROP COLUMN settled_generation;
