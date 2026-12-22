-- +goose Up

-- job の実行を始めた時刻。reconciler が、Job を動かす(suspend を外す)直前に書く。
-- 始めた後で Job が無くなっていたら作り直さない(マイグレーションのような処理を、知らない間にもう一度動かさない)ために、DB に残す。
ALTER TABLE workloads ADD COLUMN job_started_at timestamptz;

-- +goose Down
ALTER TABLE workloads DROP COLUMN job_started_at;
