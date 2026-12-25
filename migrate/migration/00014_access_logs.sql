-- +goose Up

-- Route へのアクセスの記録(dev-docs/database.md の access_logs)。書くのは logger だけ。
-- logs と同じく、日ごと(UTC)のパーティションに分け、子の表(access_logs_YYYYMMDD)は logger が作る。
-- 外部キーは張らない。Route を消すたびに、大量の行を1つずつ消さなくて済むように、保存期間で日ごとに捨てるため。
CREATE TABLE access_logs (
    id bigint GENERATED ALWAYS AS IDENTITY,
    -- 要求を受け始めた時刻
    time timestamptz NOT NULL,
    tenant_id uuid NOT NULL,
    route_id uuid NOT NULL,
    -- 受けたときの向け先
    workload_id uuid NOT NULL,
    method text NOT NULL,
    host text NOT NULL,
    -- ? から後ろ(クエリ)は入れない。URL にトークンやパスワードが入ることがあるため
    path text NOT NULL,
    status integer NOT NULL,
    -- 応答を返し終わるまでの時間(マイクロ秒)
    duration_micros bigint NOT NULL,
    sent_bytes bigint NOT NULL,
    -- 接続元。残さない設定か、分からなければ NULL
    client_ip text,
    PRIMARY KEY (time, id)
) PARTITION BY RANGE (time);

CREATE INDEX access_logs_route_time_idx ON access_logs (route_id, time, id);
CREATE INDEX access_logs_tenant_time_idx ON access_logs (tenant_id, time, id);

-- +goose Down
DROP TABLE access_logs;
