package rule

// Action は、Workload の鍵に許せる操作。
type Action string

const (
	// ActionRead は、Workload、Spec、Instance を読む。
	ActionRead Action = "workload.read"
	// ActionScale は、台数を変える。
	ActionScale Action = "workload.scale"
	// ActionRestart は、再起動する。
	ActionRestart Action = "workload.restart"
	// ActionLogs は、ログを読む。
	ActionLogs Action = "workload.logs"
)

// Valid は、知っている操作かを返す。
func (action Action) Valid() bool {
	switch action {
	case ActionRead, ActionScale, ActionRestart, ActionLogs:
		return true
	default:
		return false
	}
}
