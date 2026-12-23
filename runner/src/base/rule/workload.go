package rule

import (
	"errors"

	"github.com/google/uuid"

	sharedmodel "github.com/launchs-org/shared/model"
)

// Route、ログ、履歴などは、どれか1つの Workload を指すので、Workload が無い、削除中、は、2つ以上の機能で起きる。
var (
	// ErrWorkloadNotFound は、Workload が無い(消え終わった)ことを表す(API では 404)。
	ErrWorkloadNotFound = errors.New("Workload が見つかりません")
	// ErrWorkloadDeleting は、削除中の Workload を変えようとしたことを表す(API では 409 deleting)。
	ErrWorkloadDeleting = errors.New("Workload は削除中です")
)

// ParseWorkloadID は、文字列を Workload の ID として読む。UUID でなければ ErrWorkloadNotFound を返す。
// 形の違う ID は、あり得ない ID なので、「その Workload は無い」として扱う。
func ParseWorkloadID(raw string) (sharedmodel.WorkloadID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrWorkloadNotFound
	}
	return sharedmodel.WorkloadID(id.String()), nil
}
