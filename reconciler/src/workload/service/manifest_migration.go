package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// applyAttempts は、置き換えを試す回数。Conflict など、やり直せば通る失敗のため。
// 通らない失敗(復号できないなど)で、起動を deploy_timeout_seconds まで待たせないよう、少なくする。
const applyAttempts = 3

// ErrMigrationTimeout は、作り方の移行で置き換えた Workload の入れ替えが、時間内に終わらなかったことを表す。
var ErrMigrationTimeout = errors.New("deploy_timeout_seconds の間に、入れ替えが終わりませんでした")

// MigrationStore は、作り方の移行の失敗を記録する(repository が満たす)。
type MigrationStore interface {
	// MarkFailed は、Workload を、作り方の移行に失敗した degraded にする。その後に変えられた行(generation が違う)は変えない。
	MarkFailed(ctx context.Context, record model.WorkloadRecord) error
}

// MigrationCluster は、作り方の移行に使う Kubernetes の操作(cluster が満たす)。
type MigrationCluster interface {
	WorkloadCluster
	// Outdated は、動いているものが、今の作り方と違うか、今の作り方への入れ替えの途中かを返す。
	Outdated(ctx context.Context, workload model.Workload) (bool, error)
	// RolledOut は、今の作り方のものへの入れ替えが終わったかを返す。
	RolledOut(ctx context.Context, workload model.Workload) (bool, error)
}

// MigrationSettings は、作り方の移行の決まり。
type MigrationSettings struct {
	Parallel int           // 一度に置き換える数
	Poll     time.Duration // 入れ替えが終わったかを見る間隔
	Now      func() time.Time
}

// ManifestMigration は、作り方(manifest の組み立て方)が変わった Workload を、少しずつ置き換える仕事。
// 実行基盤の新しいバージョンを動かすときに、他のサービスより先に1回だけ動かす(reconciler migrate-manifests)。
// 起動した reconciler が一斉に置き換えて、全部の Workload が同時に再起動するのを防ぐため。
type ManifestMigration struct {
	source   WorkloadSource
	store    MigrationStore
	cluster  MigrationCluster
	secrets  SecretSource
	settings MigrationSettings
}

// NewManifestMigration は ManifestMigration を作る。
func NewManifestMigration(source WorkloadSource, store MigrationStore, cluster MigrationCluster, secrets SecretSource, settings MigrationSettings) *ManifestMigration {
	return &ManifestMigration{source: source, store: store, cluster: cluster, secrets: secrets, settings: settings}
}

// Run は、作り方の変わった Workload をすべて置き換え、入れ替えが終わるまで待つ。
// 1つの Workload の失敗では、エラーにしない(実行基盤の全体が起動できなくなるため)。
func (migration *ManifestMigration) Run(ctx context.Context) error {
	records, err := migration.source.List(ctx)
	if err != nil {
		return fmt.Errorf("Workload の一覧の読み込み: %w", err)
	}
	// 決まった数だけの worker が、1つずつ取り出して、入れ替えが終わるまで見る
	queue := make(chan model.WorkloadRecord)
	var workers sync.WaitGroup
	for range migration.settings.Parallel {
		workers.Go(func() {
			for record := range queue {
				migration.migrate(ctx, record)
			}
		})
	}
	for _, record := range records {
		// 反映の途中のものは、起動した後の reconciler が続きを行う
		if record.Settled && record.Action() == rule.ActionApply {
			queue <- record
		}
	}
	close(queue)
	workers.Wait()
	return ctx.Err()
}

// migrate は、1つの Workload を、要れば置き換える。失敗したら degraded にして、ログに残す。
func (migration *ManifestMigration) migrate(ctx context.Context, record model.WorkloadRecord) {
	if ctx.Err() != nil {
		return
	}
	attributes := []any{"workload_id", record.ID.String(), "tenant_id", record.TenantID.String()}
	workload, err := migration.secrets.restore(ctx, record)
	if err != nil {
		// まだ何も変えていないので、状態は変えない。起動した reconciler も同じ失敗をログに出す
		slog.WarnContext(ctx, "作り方の移行の確認ができません", append(attributes, "error", err)...)
		return
	}
	outdated, err := migration.cluster.Outdated(ctx, workload)
	if err != nil {
		slog.WarnContext(ctx, "作り方の移行の確認ができません", append(attributes, "error", err)...)
		return
	}
	if !outdated {
		return
	}
	slog.InfoContext(ctx, "作り方が変わったので、置き換えます", attributes...)
	err = migration.replace(ctx, record, workload)
	if err == nil || ctx.Err() != nil {
		return // 止められたときは、失敗とみなさない。もう一度動かせば続きから行う
	}
	slog.ErrorContext(ctx, "作り方の移行に失敗しました", append(attributes, "error", err)...)
	if err := migration.store.MarkFailed(ctx, record); err != nil {
		slog.ErrorContext(ctx, "作り方の移行の失敗を記録できません", append(attributes, "error", err)...)
	}
}

// replace は、Workload を置き換え、入れ替えが終わるまで待つ。
func (migration *ManifestMigration) replace(ctx context.Context, record model.WorkloadRecord, workload model.Workload) error {
	guard := func(ctx context.Context) (bool, error) {
		return migration.source.Wanted(ctx, record.ID, record.Generation)
	}
	// 下限(watcher の判断と同じ)より短い版は、正常に入れ替わっていても、必ず時間切れになってしまう
	timeout := max(workload.Spec.DeployTimeoutSeconds, sharedmodel.MinDeployTimeoutSeconds)
	deadline := migration.settings.Now().Add(time.Duration(timeout) * time.Second)
	failures := 0
	for {
		// 途中で設定が消されても戻せるよう、待っている間も、普段の反映と同じ処理を通す(違いが無ければ何も書かない)
		if err := migration.cluster.ApplyWorkload(ctx, workload, migration.secrets.Open, guard); err != nil {
			if failures++; failures >= applyAttempts {
				return err
			}
		} else {
			failures = 0
			done, err := migration.cluster.RolledOut(ctx, workload)
			if err != nil {
				slog.WarnContext(ctx, "入れ替えの様子を読めません", "workload_id", record.ID.String(), "error", err)
			}
			if done {
				return nil
			}
		}
		// 待っている間に利用者が変えたら、続きは起動した後の reconciler に任せる
		if wanted, err := guard(ctx); err == nil && !wanted {
			return nil
		}
		if !migration.settings.Now().Before(deadline) {
			return ErrMigrationTimeout
		}
		timer := time.NewTimer(migration.settings.Poll)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}
