-- +goose Up

-- コンテナの標準出力と標準エラー(dev-docs/database.md の logs)。書くのは logger だけ。
-- 時刻で日ごと(UTC)のパーティションに分ける。古い日は行を1つずつ消さずに、パーティションごと捨てられるため。
-- 日ごとの子の表(logs_YYYYMMDD)は、先の日付を SQL に書いておけないので、logger が作る。
-- 外部キーは張らない。削除した Workload と Tenant のログも、保存期間までは残すため。
CREATE TABLE logs (
    id bigint GENERATED ALWAYS AS IDENTITY,
    -- コンテナが出力した時刻(コンテナランタイムが付けた時刻。マイクロ秒まで)
    time timestamptz NOT NULL,
    -- 書いたトランザクションの番号。追尾は、動いているどのトランザクションよりも前のものだけを、
    -- この番号と id の順に読む。コミットの順番と id の順番がずれても、後から前の行が現れないようにするため
    xid xid8 NOT NULL DEFAULT pg_current_xact_id(),
    tenant_id uuid NOT NULL,
    workload_id uuid NOT NULL,
    -- Pod 名
    instance text NOT NULL,
    spec_version integer NOT NULL,
    stream text NOT NULL CHECK (stream IN ('stdout', 'stderr')),
    message text NOT NULL,
    -- 続きがある行(CRI の P)か。ランタイムは 16KiB ごとに行を分けるので、つなぐのは使う側にする
    -- (Fluent Bit でつなぐと溜める量に上限が無く、改行なしで出し続けるコンテナ 1 つで Fluent Bit が落ちるため)
    partial boolean NOT NULL DEFAULT false,
    PRIMARY KEY (time, id)
) PARTITION BY RANGE (time);

CREATE INDEX logs_workload_time_idx ON logs (workload_id, time, id);
CREATE INDEX logs_tenant_time_idx ON logs (tenant_id, time, id);
CREATE INDEX logs_workload_xid_idx ON logs (workload_id, xid, id);

-- +goose Down
DROP TABLE logs;
