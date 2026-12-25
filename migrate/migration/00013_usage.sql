-- +goose Up

-- CPU とメモリの使用量の、そのままの値(dev-docs/database.md の usage_samples)。書くのは watcher だけ。
CREATE TABLE usage_samples (
    workload_id uuid NOT NULL REFERENCES workloads (id) ON DELETE CASCADE,
    instance text NOT NULL,
    -- 実行環境が測った時刻
    time timestamptz NOT NULL,
    -- 前の値からの平均。1 コアの 100 万分の 1 が 1
    cpu_micros bigint NOT NULL CHECK (cpu_micros >= 0),
    memory_bytes bigint NOT NULL CHECK (memory_bytes >= 0),
    -- 前の値からの通信量。測れない環境では NULL
    received_bytes bigint CHECK (received_bytes >= 0),
    sent_bytes bigint CHECK (sent_bytes >= 0),
    PRIMARY KEY (workload_id, time, instance)
);

CREATE INDEX usage_samples_time_idx ON usage_samples (time);

-- 使用量を 1 分ごとにまとめたもの(dev-docs/database.md の usage_minutes)。長い期間のグラフに使う。書くのは watcher だけ。
CREATE TABLE usage_minutes (
    workload_id uuid NOT NULL REFERENCES workloads (id) ON DELETE CASCADE,
    instance text NOT NULL,
    -- その 1 分の始まり
    time timestamptz NOT NULL,
    cpu_micros_avg bigint NOT NULL,
    cpu_micros_max bigint NOT NULL,
    memory_bytes_avg bigint NOT NULL,
    memory_bytes_max bigint NOT NULL,
    received_bytes bigint,
    sent_bytes bigint,
    PRIMARY KEY (workload_id, time, instance)
);

CREATE INDEX usage_minutes_time_idx ON usage_minutes (time);

-- +goose Down
DROP TABLE usage_minutes;
DROP TABLE usage_samples;
