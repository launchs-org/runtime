package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeHistoryStore は、決めた件数の履歴を返す HistoryStore の偽物。
type fakeHistoryStore struct {
	count int
	err   error
}

// ListEvents は、id が 1 から順の履歴を返す。
func (fake fakeHistoryStore) ListEvents(context.Context, model.HistoryQuery) ([]model.WorkloadEvent, error) {
	events := make([]model.WorkloadEvent, fake.count)
	for index := range events {
		events[index] = model.WorkloadEvent{ID: int64(index + 1), Time: time.Unix(int64(100-index), 0)}
	}
	return events, fake.err
}

// ListExits は、id が 1 から順の終了を返す。
func (fake fakeHistoryStore) ListExits(context.Context, model.HistoryQuery) ([]model.InstanceExit, error) {
	exits := make([]model.InstanceExit, fake.count)
	for index := range exits {
		exits[index] = model.InstanceExit{ID: int64(index + 1), FinishedAt: time.Unix(int64(100-index), 0)}
	}
	return exits, fake.err
}

// fakeHistoryWorkloads は、Workload があるかだけを答える偽物。
type fakeHistoryWorkloads struct{ err error }

// Get は、決めたエラーを返す。
func (fake fakeHistoryWorkloads) Get(context.Context, sharedmodel.WorkloadID) (model.Workload, error) {
	return model.Workload{}, fake.err
}

// TestHistoryService_List は、続きの位置が最後に返した行になり、Workload が無いときと読めないときに失敗することを確かめる。
func TestHistoryService_List(test *testing.T) {
	broken := errors.New("読めません")
	cases := []struct {
		name        string
		count       int
		workloadErr error
		storeErr    error
		wantItems   int
		wantAfter   int64 // 0 なら続きが無い
		wantErr     error
	}{
		{name: "続きがある", count: 3, wantItems: 2, wantAfter: 2},
		{name: "ちょうど最後", count: 2, wantItems: 2},
		{name: "Workload が無い", workloadErr: rule.ErrWorkloadNotFound, wantErr: rule.ErrWorkloadNotFound},
		{name: "DB を読めない", storeErr: broken, wantErr: broken},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			svc := NewHistoryService(fakeHistoryStore{testCase.count, testCase.storeErr}, fakeHistoryWorkloads{testCase.workloadErr})
			events, eventErr := svc.ListEvents(test.Context(), model.HistoryQuery{Limit: 2})
			exits, exitErr := svc.ListExits(test.Context(), model.HistoryQuery{Limit: 2})
			if !errors.Is(eventErr, testCase.wantErr) || !errors.Is(exitErr, testCase.wantErr) {
				test.Fatalf("%v のはずが %v、%v でした", testCase.wantErr, eventErr, exitErr)
			}
			if len(events.Items) != testCase.wantItems || len(exits.Items) != testCase.wantItems || events.NextCursor != exits.NextCursor {
				test.Fatalf("%d 件のはずが %+v、%+v でした", testCase.wantItems, events, exits)
			}
			query, err := model.NewHistoryQuery("w-1", 2, events.NextCursor)
			if err != nil || (query.After != nil) != (testCase.wantAfter != 0) || (query.After != nil && query.After.ID != testCase.wantAfter) {
				test.Errorf("続きの位置は %d のはずが %+v、%v でした", testCase.wantAfter, query.After, err)
			}
		})
	}
}
