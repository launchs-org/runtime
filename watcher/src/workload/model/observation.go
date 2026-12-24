package model

import "time"

// PodProblem は、Pod に見つかった問題。Kubernetes の言葉は cluster が実行基盤の理由の code にして渡す。
type PodProblem struct {
	Code string
	// At は、問題が起きた時刻(終了した時刻など)。今の状態そのもの(待っている理由など)は、ゼロ値。
	At time.Time
}

// PodObservation は、Kubernetes にある1つの Pod(Instance)の様子。
type PodObservation struct {
	SpecVersion       int  // ラベルの版。読めなければ 0
	RestartGeneration int  // 注釈の再起動の回数。無ければ -1(再起動の仕組みの前に作られた Pod)
	Deleting          bool // 消えている途中
	Ready             bool // 条件 Ready が True
	ReadySince        time.Time
	PlacedAt          time.Time // ノードに置かれた時刻。まだなら、作られた時刻
	StartedAt         time.Time // コンテナが動き始めた時刻。動いていなければゼロ値
	Problems          []PodProblem
	ExitCode          *int      // 終わったコンテナの終了コード。終わっていなければ nil
	ExitedAt          time.Time // 終わった時刻
}

// WorkloadObservation は、Kubernetes にある Workload のものの様子(Deployment と Instance から読んだもの)。
type WorkloadObservation struct {
	DeploymentFound           bool // この Workload の Deployment がある(持ち主の違うものは、読む側が失敗にする)
	Generation                int64
	ObservedGeneration        int64 // Deployment の controller が見た世代。Generation に追いつくまでは、status の数が古い
	SpecReplicas              int
	TemplateSpecVersion       int // Pod のひな形の版。読めなければ 0
	TemplateRestartGeneration int // Pod のひな形の注釈の、再起動の回数。無ければ -1
	Replicas                  int // status の、全体の数
	UpdatedReplicas           int
	AvailableReplicas         int
	InstanceCount             int    // Instance の数。消えている途中のものを含み、終わったもの(失敗、成功)は含まない
	ReadyInstanceCount        int    // 準備ができている Instance の数。消えている途中のものは含まない
	DeploymentProblem         string // Deployment の条件から分かる理由の code(上限超過、作成の失敗)。無ければ空
	Pods                      []PodObservation
}
