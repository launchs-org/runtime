-- +goose Up

-- 状態の履歴(dev-docs/database.md の workload_events)。watcher が、状態の更新と同じトランザクションで足す。
CREATE TABLE workload_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workload_id uuid NOT NULL REFERENCES workloads (id) ON DELETE CASCADE,
    time timestamptz NOT NULL,
    -- 変わる前の状態。初めて見たときは NULL
    previous_status text,
    previous_ready_count integer,
    status text NOT NULL,
    ready_count integer NOT NULL,
    -- このときのあるべき状態。job は count と restart_generation が NULL
    count integer,
    spec_version integer NOT NULL,
    restart_generation integer,
    reasons jsonb NOT NULL
);

CREATE INDEX workload_events_workload_idx ON workload_events (workload_id, time, id);
CREATE INDEX workload_events_time_idx ON workload_events (time);

-- 終わった Instance の記録(dev-docs/database.md の instance_exits)。コンテナが終わるたびに1行。
CREATE TABLE instance_exits (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workload_id uuid NOT NULL REFERENCES workloads (id) ON DELETE CASCADE,
    instance text NOT NULL,
    spec_version integer NOT NULL,
    started_at timestamptz,
    finished_at timestamptz NOT NULL,
    exit_code integer,
    reason text NOT NULL,
    -- 同じ終了を何度見ても(watcher の再起動、リーダーの交代)、1行にする
    UNIQUE (workload_id, instance, finished_at)
);

CREATE INDEX instance_exits_workload_idx ON instance_exits (workload_id, finished_at, id);
CREATE INDEX instance_exits_finished_at_idx ON instance_exits (finished_at);

-- +goose Down
DROP TABLE instance_exits;
DROP TABLE workload_events;
