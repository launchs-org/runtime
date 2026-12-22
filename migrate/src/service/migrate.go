// Package service は migrate の手順を組み立てる。
package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	migratemodel "github.com/launchs-org/migrate/model"
	"github.com/launchs-org/shared/model"
)

// Migrator は DB にマイグレーションを適用する(migration.Up を包む)。
type Migrator interface {
	Up(ctx context.Context) error
}

// VersionReader は、つないでいる Kubernetes のバージョン(gitVersion)を返す。
type VersionReader interface {
	KubernetesVersion(ctx context.Context) (string, error)
}

// ClusterIdentifier は、つないでいるクラスタの ID を返す。
type ClusterIdentifier interface {
	ClusterUID(ctx context.Context) (string, error)
}

// ClusterRecorder は、DB とクラスタの組み合わせを記録し、確かめる。
type ClusterRecorder interface {
	RecordIfEmpty(ctx context.Context, cluster model.Cluster) error
	Verify(ctx context.Context, actualUID string) error
}

// MigrateService は、runner、reconciler、watcher、logger より先に1回だけ動かす初期化の手順。
type MigrateService struct {
	version    VersionReader
	migrator   Migrator
	identifier ClusterIdentifier
	recorder   ClusterRecorder
	now        func() time.Time // テストで時刻を決められるように外から渡す
}

// NewMigrateService は MigrateService を作る。
func NewMigrateService(version VersionReader, migrator Migrator, identifier ClusterIdentifier, recorder ClusterRecorder, now func() time.Time) *MigrateService {
	return &MigrateService{version: version, migrator: migrator, identifier: identifier, recorder: recorder, now: now}
}

// Run は初期化の手順を順に行う。
//
//  1. Kubernetes のバージョンが動かせる範囲の中かを確かめる(外なら、DB にもクラスタの記録にも触れずに失敗する)
//  2. DB のマイグレーションを適用する(テーブルが無ければ、記録もできないので先に行う)
//  3. つないでいるクラスタの ID を取り出す
//  4. まだ記録が無ければ記録する(初めて動いたとき)
//  5. 記録とクラスタが同じかを確かめる。違えばエラーにして、他のサービスを起動させない
//
// 作り方の移行(manifest の置き換え)は、この後に、reconciler のイメージの migrate-manifests が行う。
func (svc *MigrateService) Run(ctx context.Context) error {
	if err := svc.checkKubernetesVersion(ctx); err != nil {
		return err
	}
	if err := svc.migrator.Up(ctx); err != nil {
		return err
	}

	clusterUID, err := svc.identifier.ClusterUID(ctx)
	if err != nil {
		return fmt.Errorf("クラスタの ID の取得: %w", err)
	}
	cluster, err := model.NewCluster(clusterUID, svc.now())
	if err != nil {
		return err
	}
	if err := svc.recorder.RecordIfEmpty(ctx, cluster); err != nil {
		return err
	}
	if err := svc.recorder.Verify(ctx, clusterUID); err != nil {
		return err
	}
	slog.InfoContext(ctx, "DB とクラスタの組み合わせを確かめました", "cluster_uid", clusterUID)
	return nil
}

// checkKubernetesVersion は、Kubernetes のバージョンを読み、動かせる範囲の中かを確かめる。
// 外れたクラスタには何も書かないよう、他の手順より先に行う。
func (svc *MigrateService) checkKubernetesVersion(ctx context.Context) error {
	gitVersion, err := svc.version.KubernetesVersion(ctx)
	if err != nil {
		return err
	}
	version, err := migratemodel.NewKubernetesVersion(gitVersion)
	if err != nil {
		return fmt.Errorf("Kubernetes のバージョンの確認: %w", err)
	}
	if err := version.CheckSupported(); err != nil {
		return fmt.Errorf("Kubernetes のバージョンの確認: %w", err)
	}
	slog.InfoContext(ctx, "Kubernetes のバージョンを確かめました", "kubernetes_version", gitVersion)
	return nil
}
