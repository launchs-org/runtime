package repository

import (
	"context"
	"database/sql"

	"github.com/launchs-org/migration"
)

// MigrationRepository は番号付きの SQL(migration パッケージに埋め込んだもの)を DB に適用する。
type MigrationRepository struct {
	db *sql.DB
}

// NewMigrationRepository は MigrationRepository を作る。
// goose は database/sql の接続を使うので、GORM の内側のコネクションプールを渡す。
func NewMigrationRepository(db *sql.DB) *MigrationRepository {
	return &MigrationRepository{db: db}
}

// Up はまだ適用していない SQL を、番号の順にすべて適用する。
func (repo *MigrationRepository) Up(ctx context.Context) error {
	return migration.Up(ctx, repo.db)
}
