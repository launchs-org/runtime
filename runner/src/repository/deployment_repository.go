// Package repository は PostgreSQL へのアクセスを担当する。
// 業務上の判断はせず、読み書きだけを行う。
package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/model"
)

// DeploymentRepository はデプロイ情報を PostgreSQL に保存する。
type DeploymentRepository struct {
	db *gorm.DB // GORM の接続
}

// NewDeploymentRepository は DeploymentRepository を作成する。
func NewDeploymentRepository(db *gorm.DB) *DeploymentRepository {
	return &DeploymentRepository{db: db}
}

// CreateInTransaction はトランザクションの中でデプロイ情報を登録し、続けて apply を実行する。
// apply が成功すればコミットし、失敗すれば(途中で runner が落ちた場合も)登録は取り消される。
// 同じ名前を同時に登録した場合、後の方は先のトランザクションが終わるまで待たされる。
// 作成日時は、GORM が引数の deployment に書き戻す。
func (repo *DeploymentRepository) CreateInTransaction(ctx context.Context, deployment *model.Deployment, apply func() error) error {
	// 関数が nil を返せばコミット、エラーを返せばロールバックされる
	return repo.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Create(deployment).Error; err != nil {
			// 一意制約違反は「名前の重複」なので、model のエラーに置き換える
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return model.ErrAlreadyExists
			}
			return err
		}
		return apply()
	})
}

// UpdateInTransaction は行ロックをかけてレプリカ数と状態を変更する。処理の順番は次のとおり。
//  1. 対象の行をロックして読み込む(SELECT ... FOR UPDATE)
//  2. change で値を変更して保存する
//  3. apply を実行する
//
// change か apply が失敗すれば、変更は取り消される。
// 同じ行への同時の変更は、先のトランザクションが終わるまで 1 で待たされる。
func (repo *DeploymentRepository) UpdateInTransaction(
	ctx context.Context,
	id uuid.UUID,
	namespace string,
	change func(*model.Deployment) error,
	apply func(*model.Deployment) error,
) (model.Deployment, error) {
	var deployment model.Deployment

	err := repo.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		// 1. 対象の行をロックして読み込む
		if err := lockDeployment(transaction, id, namespace, &deployment); err != nil {
			return err
		}

		// 2. DB のエラーはクラスタを変更する前に分かるように、先に保存する
		if err := change(&deployment); err != nil {
			return err
		}
		// Select を付けると、0 のような値も保存される
		if err := transaction.Model(&deployment).Select("replicas", "status").Updates(&deployment).Error; err != nil {
			return err
		}

		// 3. クラスタに反映する
		return apply(&deployment)
	})
	if err != nil {
		return model.Deployment{}, err
	}
	return deployment, nil
}

// lockDeployment は対象の行をロックして読み込む(SELECT ... FOR UPDATE)。
// 他の namespace のデプロイは操作できないようにする。無ければ model.ErrNotFound を返す。
func lockDeployment(transaction *gorm.DB, id uuid.UUID, namespace string, deployment *model.Deployment) error {
	err := transaction.
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND namespace = ?", id, namespace).
		First(deployment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.ErrNotFound
	}
	return err
}
