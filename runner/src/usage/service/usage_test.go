package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/usage/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// errStore は、DB の失敗を表す、テストのエラー。
var errStore = errors.New("読めない")

// fakeStore は、決めた値かエラーを返し、点を読んだかを記録する偽物。
type fakeStore struct {
	resourcesErr, pointsErr error
	read                    bool
}

func (fake *fakeStore) Resources(context.Context, sharedmodel.WorkloadID) (model.Resources, error) {
	return model.Resources{CPUMillis: 500, MemoryMiB: 256}, fake.resourcesErr
}

func (fake *fakeStore) Points(context.Context, model.Query) ([]model.Point, error) {
	fake.read = true
	return []model.Point{{Instances: 2}}, fake.pointsErr
}

// TestUsageService_Read は、条件、Workload の有無、読み出しの順に確かめ、途中の失敗で止まることを確かめる。
func TestUsageService_Read(test *testing.T) {
	negative := -1
	cases := []struct {
		name  string
		store *fakeStore
		input model.QueryInput
		want  error // nil なら成功
		read  bool
	}{
		{name: "割り当てと点を返す", store: &fakeStore{}, read: true},
		{name: "Workload が無ければ、点を読まない", store: &fakeStore{resourcesErr: rule.ErrWorkloadNotFound}, want: rule.ErrWorkloadNotFound},
		{name: "点が読めなければ失敗", store: &fakeStore{pointsErr: errStore}, want: errStore, read: true},
		{name: "条件の間違いは、DB を読まずに断る", store: &fakeStore{}, input: model.QueryInput{StepSeconds: &negative}, want: &rule.InputError{}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			usage, err := NewUsageService(testCase.store, time.Now).Read(test.Context(), "w", testCase.input)
			var inputErr *rule.InputError
			if errors.As(testCase.want, &inputErr) {
				if !errors.As(err, &inputErr) {
					test.Errorf("入力の間違いのはずが %v でした", err)
				}
			} else if !errors.Is(err, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
			if testCase.store.read != testCase.read {
				test.Errorf("点を読んだか %v のはずが %v でした", testCase.read, testCase.store.read)
			}
			if testCase.want == nil && (usage.Resources.CPUMillis != 500 || len(usage.Points) != 1) {
				test.Errorf("使用量が違います: %+v", usage)
			}
		})
	}
}
