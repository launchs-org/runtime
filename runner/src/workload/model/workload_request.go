package model

import (
	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// WorkloadInput は、API で受け取った Workload の作成の要求。
type WorkloadInput struct {
	Name  string
	Type  string
	Count *int
	Spec  SpecInput
}

// WorkloadRequest は、確かめ終えた Workload の作成の要求。
type WorkloadRequest struct {
	kind  sharedmodel.WorkloadType
	name  Name
	count Count
	spec  Spec
}

// NewWorkloadRequest は、作成の要求を確かめて作る。
// name、type、count、Spec のすべての誤りを集めて、項目の場所つきで InputError にする。
// 台数は long_running だけの項目なので、long_running では省くと断り、job では送ると断る。
func NewWorkloadRequest(input WorkloadInput, limits rule.Limits) (WorkloadRequest, error) {
	list := &problemList{}
	kind := sharedmodel.WorkloadType(input.Type)
	request := WorkloadRequest{kind: kind, spec: newSpec(list, "spec", input.Spec, limits, kind)}

	if message := rule.Name(input.Name); message != "" {
		list.Add("name", message)
	}
	request.name = Name(input.Name)

	switch kind {
	case sharedmodel.WorkloadTypeLongRunning:
		if message := countProblem(input.Count, limits); message != "" {
			list.Add("count", message)
		} else {
			request.count = Count(*input.Count)
		}
	case sharedmodel.WorkloadTypeJob:
		if input.Count != nil {
			list.Add("count", "job では使えません")
		}
	default:
		list.Add("type", "long_running か job にしてください")
	}
	if err := list.err(); err != nil {
		return WorkloadRequest{}, err
	}
	return request, nil
}

// Type は Workload の種類を返す。
func (request WorkloadRequest) Type() sharedmodel.WorkloadType { return request.kind }

// Name は Workload の name を返す。
func (request WorkloadRequest) Name() Name { return request.name }

// Count は台数を返す。
func (request WorkloadRequest) Count() Count { return request.count }

// Spec は Spec(まだ版と digest が決まっていない)を返す。
func (request WorkloadRequest) Spec() Spec { return request.spec }
