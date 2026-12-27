package model

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// maxPipelineSteps は、1つのパイプラインの step の最大の数。
	maxPipelineSteps = 20
	// defaultPipelineTimeoutSeconds は、全体の制限時間の既定値(1 時間)。
	defaultPipelineTimeoutSeconds = 3600
	// workspaceVolumePrefix は、workspace の Volume の name の先頭。後ろにパイプラインの ID を付ける。
	// 利用者の Volume の name と重ならないようにするため。
	workspaceVolumePrefix = "ws-"
)

var (
	// ErrPipelineNotFound は、パイプラインが無い(消え終わった)ことを表す(API では 404)。
	ErrPipelineNotFound = errors.New("パイプラインが見つかりません")
	// ErrPipelineNameTaken は、同じ name のパイプラインが Tenant の中にあることを表す(API では 409 name_taken)。
	ErrPipelineNameTaken = errors.New("同じ name のパイプラインがあります")
	// ErrPipelineStep は、パイプラインの step を単独で削除しようとしたことを表す(API では 409 pipeline_step)。
	ErrPipelineStep = errors.New("パイプラインの step は、単独では削除できません")
	// ErrWorkspaceQuotaExceeded は、workspace を作ると Volume の容量の合計が Tenant の上限を超えることを表す(API では 409 quota_exceeded)。
	ErrWorkspaceQuotaExceeded = errors.New("Tenant の Volume の容量の合計が上限を超えます")
)

// PipelineInput は、API で受け取ったパイプラインの作成の要求。省かれた項目は nil か空。
type PipelineInput struct {
	Name           string
	TimeoutSeconds *int
	Workspace      *WorkspaceInput // 省けば、workspace を作らない
	Steps          []PipelineStepInput
}

// WorkspaceInput は、step の間でファイルを渡す Volume の指定。
type WorkspaceInput struct {
	SizeGiB *int
	Path    string // 全部の step のマウント先
}

// PipelineStepInput は、1つの step。Spec は job の Spec。
type PipelineStepInput struct {
	Name string
	Spec SpecInput
}

// Workspace は、確かめ終えた workspace の指定。
type Workspace struct {
	SizeGiB int
	Path    string
}

// PipelineRequest は、確かめ終えたパイプラインの作成の要求。
type PipelineRequest struct {
	id             sharedmodel.PipelineID
	name           Name
	timeoutSeconds int
	workspace      *Workspace
	steps          []WorkloadRequest
}

// WorkspaceVolumeName は、パイプラインの workspace の Volume の name を返す。
func WorkspaceVolumeName(id sharedmodel.PipelineID) string {
	return workspaceVolumePrefix + id.String()
}

// NewPipelineRequest は、作成の要求を確かめて作る。全部の step の誤りを集めて、項目の場所つきで InputError にする
// (1つでも誤りがあれば、何も作らない)。step は job で、name は「パイプラインの name - step の name」になる。
// workspace があれば、全部の step の mounts に足してから確かめる。files や mounts との重なりも、同じ確認で断るため。
func NewPipelineRequest(id sharedmodel.PipelineID, input PipelineInput, limits rule.Limits) (PipelineRequest, error) {
	list := &problemList{}
	request := PipelineRequest{id: id, name: Name(input.Name)}
	nameMessage := rule.Name(input.Name)
	if nameMessage != "" {
		list.Add("name", nameMessage)
	}
	request.timeoutSeconds = pickSeconds(list, "timeout_seconds", input.TimeoutSeconds,
		secondsRange{fallback: defaultPipelineTimeoutSeconds, minimum: 1, maximum: limits.MaxJobTimeoutSeconds})
	request.workspace = newWorkspace(list, input.Workspace, limits)
	if len(input.Steps) == 0 || len(input.Steps) > maxPipelineSteps {
		list.Add("steps", fmt.Sprintf("1 個以上 %d 個以下にしてください", maxPipelineSteps))
		return PipelineRequest{}, list.err()
	}
	taken := map[string]bool{}
	for index, step := range input.Steps {
		prefix := "steps[" + strconv.Itoa(index) + "]"
		full := input.Name + "-" + step.Name
		switch message := rule.Name(step.Name); {
		case message != "":
			list.Add(prefix+".name", message)
		case taken[step.Name]:
			list.Add(prefix+".name", "同じ name の step がほかにあります")
		case nameMessage == "" && rule.Name(full) != "":
			list.Add(prefix+".name", "パイプラインの name と - でつないで 63 文字以内にしてください")
		}
		taken[step.Name] = true
		spec := newStepSpec(list, prefix, step.Spec, request, limits)
		request.steps = append(request.steps, WorkloadRequest{kind: sharedmodel.WorkloadTypeJob, name: Name(full), spec: spec})
	}
	if err := list.err(); err != nil {
		return PipelineRequest{}, err
	}
	return request, nil
}

// newWorkspace は、workspace の指定を確かめる。無ければ nil。誤りがあるときも nil(step の確認に使わないため)。
func newWorkspace(list *problemList, input *WorkspaceInput, limits rule.Limits) *Workspace {
	if input == nil {
		return nil
	}
	valid := true
	size := 0
	if input.SizeGiB == nil {
		list.Add("workspace.size_gib", "必須です")
		valid = false
	} else if message := rule.Range(*input.SizeGiB, 1, limits.MaxVolumeGiB); message != "" {
		list.Add("workspace.size_gib", message)
		valid = false
	} else {
		size = *input.SizeGiB
	}
	if message := filePathProblem(input.Path); message != "" {
		list.Add("workspace.path", message)
		valid = false
	}
	if !valid {
		return nil
	}
	return &Workspace{SizeGiB: size, Path: input.Path}
}

// withWorkspace は、workspace があれば、step の mounts に足した Spec の入力を返す。利用者の mounts の後ろに足すのは、
// 利用者の指定の添字が、応答の項目の場所とずれないようにするため。
func withWorkspace(input SpecInput, workspace *Workspace, id sharedmodel.PipelineID) SpecInput {
	if workspace != nil {
		input.Mounts = append(append([]MountInput{}, input.Mounts...), MountInput{Volume: WorkspaceVolumeName(id), Path: workspace.Path})
	}
	return input
}

// newStepSpec は、step の Spec を、workspace の mounts を足して job の Spec として確かめる。
// 足した mounts の誤りは、利用者が送っていない項目を指さないように、workspace の誤りにする。
func newStepSpec(list *problemList, prefix string, input SpecInput, request PipelineRequest, limits rule.Limits) Spec {
	workspace := request.workspace
	found := &problemList{}
	spec := newSpec(found, prefix+".spec", withWorkspace(input, workspace, request.id), limits, sharedmodel.WorkloadTypeJob)
	list.tooLarge = list.tooLarge || found.tooLarge
	var invalid *rule.InputError
	if !errors.As(found.Err(), &invalid) {
		return spec
	}
	mounts := prefix + ".spec.mounts"
	added := fmt.Sprintf("%s[%d].path", mounts, len(input.Mounts))
	for _, problem := range invalid.Problems {
		switch {
		case workspace != nil && problem.Field == added:
			list.Add("workspace.path", prefix+": "+problem.Message)
		case workspace != nil && problem.Field == mounts:
			list.Add(mounts, fmt.Sprintf("workspace の分を含めて %d 個までにしてください", maxMounts))
		default:
			list.Add(problem.Field, problem.Message)
		}
	}
	return spec
}

// ID は、パイプラインの ID を返す。
func (request PipelineRequest) ID() sharedmodel.PipelineID { return request.id }

// Name は、パイプラインの name を返す。
func (request PipelineRequest) Name() Name { return request.name }

// Workspace は、workspace の指定を返す。無ければ nil。
func (request PipelineRequest) Workspace() *Workspace { return request.workspace }

// Steps は、実行順の step(job の Workload の作成の要求)を返す。
func (request PipelineRequest) Steps() []WorkloadRequest { return request.steps }
