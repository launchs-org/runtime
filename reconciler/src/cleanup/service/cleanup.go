// Package service は、DB に行の無いものの片付け を Kubernetes に反映する手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/launchs-org/reconciler/cleanup/model"
)

// CleanupStore は、片付けに使う DB の読み書き(repository が満たす)。
type CleanupStore interface {
	ExistingIDs(ctx context.Context) (model.ExistingIDs, error)
}

// CleanupCluster は、片付けに使う Kubernetes の操作(cluster が満たす)。
type CleanupCluster interface {
	ListManaged(ctx context.Context) ([]model.ManagedObject, error)
	DeleteManaged(ctx context.Context, object model.ManagedObject) error
}

// VersionCleaner は、もう使わない、古い版と鍵を片付ける(Workload の機能が満たす)。
type VersionCleaner interface {
	Clean(ctx context.Context) error
}

// CleanupStep は、DB に行の無いものと、古い版の ConfigMap と Secret を片付ける仕事(shared/service の Step)。
type CleanupStep struct {
	store    CleanupStore
	cluster  CleanupCluster
	versions VersionCleaner
	interval time.Duration // 片付ける間隔。普段は起きないことなので、毎回は見ない
	now      func() time.Time
	next     time.Time // 次に片付ける時刻
}

// NewCleanupStep は CleanupStep を作る。
func NewCleanupStep(store CleanupStore, cluster CleanupCluster, versions VersionCleaner, interval time.Duration, now func() time.Time) *CleanupStep {
	return &CleanupStep{store: store, cluster: cluster, versions: versions, interval: interval, now: now}
}

// Name はログと区間に出す、仕事の名前。
func (step *CleanupStep) Name() string {
	return "cleanup"
}

// Run は、間隔が過ぎていれば片付ける。1つの失敗で、他を止めない。
func (step *CleanupStep) Run(ctx context.Context) error {
	if step.now().Before(step.next) {
		return nil
	}
	step.next = step.now().Add(step.interval)
	return errors.Join(step.deleteOrphans(ctx), step.versions.Clean(ctx))
}

// deleteOrphans は、DB に行の無いものを消す。
//
// Kubernetes の一覧を先に、DB を後に読む。reconciler は行ができた後にしか作らないので、一覧にあって、後から読んだ DB に
// 行が無ければ、行は消えたと分かる。逆の順番だと、間に作られたものを、行が無いと間違えて消してしまう。
func (step *CleanupStep) deleteOrphans(ctx context.Context) error {
	objects, err := step.cluster.ListManaged(ctx)
	if err != nil {
		return err
	}
	existing, err := step.store.ExistingIDs(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, object := range objects {
		attributes := []any{"kind", string(object.Kind), "namespace", object.Namespace, "name", object.Name}
		if !object.Identified() {
			slog.WarnContext(ctx, "実行基盤の印がありますが、ID のラベルが無いので消しません", attributes...)
			continue
		}
		if existing.Has(object) {
			continue
		}
		slog.WarnContext(ctx, "DB に行が無いので消します", append(attributes, "id", object.OwnerID)...)
		if err := step.cluster.DeleteManaged(ctx, object); err != nil {
			failures = append(failures, fmt.Errorf("%s/%s: %w", object.Namespace, object.Name, err))
		}
	}
	return errors.Join(failures...)
}
