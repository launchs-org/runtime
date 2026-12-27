package model

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// pipelineLimits は、パイプラインの確認に使う上限。
func pipelineLimits() rule.Limits {
	return rule.Limits{MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxVolumeGiB: 100, MaxJobRetries: 10, MaxJobTimeoutSeconds: 86400}
}

// stepInput は、イメージだけの step を作る。
func stepInput(name string) PipelineStepInput {
	return PipelineStepInput{Name: name, Spec: SpecInput{Image: "nginx"}}
}

// TestPipeline_Request は、step の数、name、job でない項目、workspace の確認で、誤りの場所が返ることを確かめる。
func TestPipeline_Request(test *testing.T) {
	size, zero := 1, 0
	many := make([]PipelineStepInput, maxPipelineSteps+1)
	for index := range many {
		many[index] = stepInput("s" + strings.Repeat("a", index+1))
	}
	secretValue := secret.NewValue("x")
	cases := []struct {
		name  string
		input PipelineInput
		field string // 空なら通る
	}{
		{"2 step と workspace", PipelineInput{Name: "ci", Workspace: &WorkspaceInput{SizeGiB: &size, Path: "/work"}, Steps: []PipelineStepInput{stepInput("build"), stepInput("push")}}, ""},
		{"step が無い", PipelineInput{Name: "ci"}, "steps"},
		{"step が多すぎる", PipelineInput{Name: "ci", Steps: many}, "steps"},
		{"step が上限", PipelineInput{Name: "ci", Steps: many[:maxPipelineSteps]}, ""},
		{"name の重複", PipelineInput{Name: "ci", Steps: []PipelineStepInput{stepInput("a"), stepInput("a")}}, "steps[1].name"},
		{"つないで 63 文字", PipelineInput{Name: strings.Repeat("p", 31), Steps: []PipelineStepInput{stepInput(strings.Repeat("s", 31))}}, ""},
		{"つないで 64 文字", PipelineInput{Name: strings.Repeat("p", 32), Steps: []PipelineStepInput{stepInput(strings.Repeat("s", 31))}}, "steps[0].name"},
		{"job でない項目", PipelineInput{Name: "ci", Steps: []PipelineStepInput{{Name: "a", Spec: SpecInput{Image: "nginx", Ports: []PortInput{{Name: "http", Port: 80, Protocol: "http"}}}}}}, "steps[0].spec.ports"},
		{"workspace の大きさ", PipelineInput{Name: "ci", Workspace: &WorkspaceInput{SizeGiB: &zero, Path: "/work"}, Steps: []PipelineStepInput{stepInput("a")}}, "workspace.size_gib"},
		{"workspace の path", PipelineInput{Name: "ci", Workspace: &WorkspaceInput{SizeGiB: &size, Path: "work"}, Steps: []PipelineStepInput{stepInput("a")}}, "workspace.path"},
		{"workspace が files と重なる", PipelineInput{Name: "ci", Workspace: &WorkspaceInput{SizeGiB: &size, Path: "/work"}, Steps: []PipelineStepInput{{Name: "a", Spec: SpecInput{Image: "nginx", Files: []FileInput{{Path: "/work/a", Content: &secretValue}}}}}}, "workspace.path"},
		{"workspace が利用者の mounts と重なる", PipelineInput{Name: "ci", Workspace: &WorkspaceInput{SizeGiB: &size, Path: "/work"}, Steps: []PipelineStepInput{{Name: "a", Spec: SpecInput{Image: "nginx", Mounts: []MountInput{{Volume: "data", Path: "/work"}}}}}}, "workspace.path"},
		{"workspace を足すと mounts が多すぎる", PipelineInput{Name: "ci", Workspace: &WorkspaceInput{SizeGiB: &size, Path: "/work"}, Steps: []PipelineStepInput{{Name: "a", Spec: SpecInput{Image: "nginx", Mounts: fullMounts()}}}}, "steps[0].spec.mounts"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewPipelineRequest("p1", testCase.input, pipelineLimits())
			if testCase.field == "" {
				if err != nil {
					test.Errorf("通るはずが %v でした", err)
				}
				return
			}
			var invalid *rule.InputError
			if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != testCase.field {
				test.Errorf("%s だけが断られるはずが %v でした", testCase.field, err)
			}
		})
	}
}

// TestPipeline_New は、step の Workload が、順番を持つ job になり、最初は pending、削除は単独ではできないことを確かめる。
func TestPipeline_New(test *testing.T) {
	size := 2
	request, err := NewPipelineRequest("p1", PipelineInput{
		Name: "ci", Workspace: &WorkspaceInput{SizeGiB: &size, Path: "/work"}, Steps: []PipelineStepInput{stepInput("build"), stepInput("push")},
	}, pipelineLimits())
	if err != nil {
		test.Fatal(err)
	}
	pipeline := NewPipeline("t1", request, []sharedmodel.WorkloadID{"w1", "w2"}, time.Now())
	if pipeline.Status() != PipelineRunning || len(pipeline.Steps()) != 2 {
		test.Fatalf("running の 2 step のはずが %s、%d でした", pipeline.Status(), len(pipeline.Steps()))
	}
	for index, step := range pipeline.Steps() {
		record := step.Record()
		mounts := request.Steps()[index].Spec().Mounts()
		if step.Type() != sharedmodel.WorkloadTypeJob || step.Status() != WorkloadPending || *record.StepIndex != index || *record.PipelineID != "p1" {
			test.Errorf("順番 %d の pending の job のはずが %+v でした", index, record)
		}
		if len(mounts) != 1 || mounts[0].Volume() != "ws-p1" || mounts[0].Path() != "/work" {
			test.Errorf("workspace をマウントするはずが %+v でした", mounts)
		}
		checkStepDeletion(test, step)
	}
	if pipeline.StepName(pipeline.Steps()[1]) != "push" {
		test.Errorf("step の name は push のはずが %q でした", pipeline.StepName(pipeline.Steps()[1]))
	}
	pipeline.RequestDelete(time.Now())
	if pipeline.Status() != PipelineDeleting {
		test.Errorf("deleting のはずが %s でした", pipeline.Status())
	}
}

// checkStepDeletion は、step が単独で削除できず、削除中なら重ねた削除が通ることを確かめる。
func checkStepDeletion(test *testing.T, step Workload) {
	test.Helper()
	if !errors.Is(step.CheckDeletable(), ErrPipelineStep) {
		test.Error("step は単独で削除できないはずです")
	}
	step.RequestDelete(time.Now())
	if err := step.CheckDeletable(); err != nil {
		test.Errorf("削除中の step への重ねた削除は通るはずが %v でした", err)
	}
}

// fullMounts は、上限ちょうどの数の mounts を作る。
func fullMounts() []MountInput {
	mounts := make([]MountInput, maxMounts)
	for index := range mounts {
		mounts[index] = MountInput{Volume: "data", Path: "/data" + strconv.Itoa(index)}
	}
	return mounts
}
