// Package service は logger の手順を組み立てる。値の決まりは model に置く。
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/launchs-org/logger/model"
)

// LogWriter は、ログをまとめて書く(repository.LogRepository)。
type LogWriter interface {
	// Insert はまとめて書く。全部入るか、全部入らないか。日のパーティションが無ければ model.ErrPartitionMissing を返す。
	Insert(ctx context.Context, entries []model.Entry) error
	// EnsurePartitions は日ごとの子の表を、無いものだけ作る。
	EnsurePartitions(ctx context.Context, days []model.Day) error
}

// IngestObserver は、受け取りの結果を数える(メトリクス)。
type IngestObserver interface {
	// Received は、受け取った件数を数える。
	Received(count int)
	// Dropped は、捨てた件数を、理由ごとに数える。
	Dropped(reason string, count int)
	// Truncated は、長すぎて切った件数を数える。
	Truncated(count int)
	// WriteFailed は、書き込みに失敗した回数を数える。
	WriteFailed()
	// Written は、書き込みにかかった時間と、いちばん古い行の遅れ(行の時刻から書けるまで)を記録する。
	Written(duration, lag time.Duration)
}

// IngestService は、Fluent Bit から届いたログを検証して書く。
type IngestService struct {
	store    LogWriter
	policy   model.EntryPolicy
	now      func() time.Time // 時計(時刻の判断をテストで決められるよう外から受け取る)
	observer IngestObserver
	retain   model.Retention
}

// NewIngestService は IngestService を作る。
func NewIngestService(store LogWriter, policy model.EntryPolicy, retention model.Retention, now func() time.Time, observer IngestObserver) *IngestService {
	return &IngestService{store: store, policy: policy, retain: retention, now: now, observer: observer}
}

// Ingest は、受け取った行を検証し、通ったものを1回で書く。
// malformed は、本文の中で読めなかった件数(controller が数える)。1件の不正で、同じ本文のほかの行を巻き込まない。
// 書けなければエラーを返す(Fluent Bit に送り直してもらうため)。
func (svc *IngestService) Ingest(ctx context.Context, raws []model.RawEntry, malformed int) (model.IngestResult, error) {
	now := svc.now()
	svc.observer.Received(len(raws) + malformed)
	entries, dropped, truncated := svc.build(raws, now)
	if malformed > 0 {
		svc.observer.Dropped(model.DropReason(model.ErrMalformed), malformed)
	}
	if truncated > 0 {
		svc.observer.Truncated(truncated)
	}
	result := model.IngestResult{Accepted: len(entries), Dropped: dropped + malformed}
	if len(entries) == 0 {
		return result, nil
	}
	if err := svc.write(ctx, entries, now); err != nil {
		return model.IngestResult{}, err
	}
	return result, nil
}

// build は、1件ずつ検証する。捨てた件数と、切った件数も返す。
func (svc *IngestService) build(raws []model.RawEntry, now time.Time) (entries []model.Entry, dropped, truncated int) {
	entries = make([]model.Entry, 0, len(raws))
	reasons := map[string]int{}
	for _, raw := range raws {
		entry, err := svc.policy.Build(raw, now)
		if err != nil {
			reasons[model.DropReason(err)]++
			dropped++
			continue
		}
		if entry.Truncated() {
			truncated++
		}
		entries = append(entries, entry)
	}
	for reason, count := range reasons {
		svc.observer.Dropped(reason, count)
	}
	return entries, dropped, truncated
}

// write は書く。日のパーティションが無ければ、保存期間の中の日だけ作って、もう一度書く。
func (svc *IngestService) write(ctx context.Context, entries []model.Entry, now time.Time) error {
	started := svc.now()
	err := svc.store.Insert(ctx, entries)
	if errors.Is(err, model.ErrPartitionMissing) {
		if err = svc.store.EnsurePartitions(ctx, svc.missingDays(entries, now)); err == nil {
			err = svc.store.Insert(ctx, entries)
		}
	}
	if err != nil {
		svc.observer.WriteFailed()
		return fmt.Errorf("ログの書き込み: %w", err)
	}
	svc.observer.Written(svc.now().Sub(started), now.Sub(oldest(entries)))
	return nil
}

// missingDays は、書く行の日のうち、いま作ってよい日(保存期間の中)を、重複なしで返す。
// 期間を過ぎた日を作ると、捨てたはずのパーティションが戻ってしまうため、ここで除く。
func (svc *IngestService) missingDays(entries []model.Entry, now time.Time) []model.Day {
	seen := map[model.Day]bool{}
	var days []model.Day
	for _, entry := range entries {
		day := model.NewDay(entry.Time)
		if seen[day] || !svc.retain.Keeps(day, now) {
			continue
		}
		seen[day] = true
		days = append(days, day)
	}
	return days
}

// oldest は、行のうち、いちばん古い時刻を返す。
func oldest(entries []model.Entry) time.Time {
	first := entries[0].Time
	for _, entry := range entries[1:] {
		if entry.Time.Before(first) {
			first = entry.Time
		}
	}
	return first
}
