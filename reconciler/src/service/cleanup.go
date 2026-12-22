package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/launchs-org/reconciler/model"
)

// cleanupPages は、1回に見るページの数。溜まっていても、ほかの反映を長く止めないため。残りは次の回に続きから見る。
const cleanupPages = 10

// CleanupStore は、片付けに使う DB の読み書き(repository が満たす)。
type CleanupStore interface {
	ExistingIDs(ctx context.Context) (model.ExistingIDs, error)
	ListOldVersions(ctx context.Context, keep int, after model.CleanupCursor) (model.CleanupPage, error)
	ListRevokedKeys(ctx context.Context, after model.CleanupCursor) (model.CleanupPage, error)
	// Prunable は、版を、今も片付けてよいかを返す。
	Prunable(ctx context.Context, old model.OldVersion, keep int) (bool, error)
	// DeleteOldVersion は、版の行を消す。その間に今の版に戻っていれば false。
	DeleteOldVersion(ctx context.Context, old model.OldVersion, keep int) (bool, error)
	DeleteRevokedKey(ctx context.Context, keyID string) error
}

// CleanupCluster は、片付けに使う Kubernetes の操作(cluster が満たす)。
type CleanupCluster interface {
	ListManaged(ctx context.Context) ([]model.ManagedObject, error)
	DeleteManaged(ctx context.Context, object model.ManagedObject) error
	DeleteOldVersion(ctx context.Context, old model.OldVersion) error
}

// CleanupSettings は、片付けの決まり。
type CleanupSettings struct {
	Interval time.Duration // 片付ける間隔。普段は起きないことなので、毎回は見ない
	Keep     int           // 残す版の数(番号の大きい方から)
}

// CleanupStep は、DB に行の無いものと、古い版の ConfigMap と Secret を片付ける仕事(shared/service の Step)。
type CleanupStep struct {
	store    CleanupStore
	cluster  CleanupCluster
	settings CleanupSettings
	now      func() time.Time
	next     time.Time // 次に片付ける時刻
	// どこまで見たか。失敗し続けるものがあっても、後ろのものへ進めるように、回をまたいで持つ
	versionsAfter, keysAfter model.CleanupCursor
}

// NewCleanupStep は CleanupStep を作る。
func NewCleanupStep(store CleanupStore, cluster CleanupCluster, settings CleanupSettings, now func() time.Time) *CleanupStep {
	return &CleanupStep{store: store, cluster: cluster, settings: settings, now: now}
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
	step.next = step.now().Add(step.settings.Interval)
	return errors.Join(step.deleteOrphans(ctx), step.deleteRevokedKeys(ctx), step.deleteOldVersions(ctx))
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

// eachPage は、cursor の続きから、決まったページ数まで読み、1つずつ片付ける。1つの失敗で、他を止めない。
func eachPage(cursor *model.CleanupCursor, list func(after model.CleanupCursor) (model.CleanupPage, error), clean func(old model.OldVersion) error) error {
	var failures []error
	for range cleanupPages {
		page, err := list(*cursor)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		for _, old := range page.Items {
			if err := clean(old); err != nil {
				failures = append(failures, fmt.Errorf("Workload %s の版 %d の片付け: %w", old.Ref.ID, old.Version, err))
			}
		}
		if *cursor = page.Next; page.Next == (model.CleanupCursor{}) {
			break // 最後まで見た。次の回は最初から
		}
	}
	return errors.Join(failures...)
}

// deleteRevokedKeys は、使えなくなった鍵の Secret を消してから、行を消す。
func (step *CleanupStep) deleteRevokedKeys(ctx context.Context) error {
	return eachPage(&step.keysAfter, func(after model.CleanupCursor) (model.CleanupPage, error) {
		return step.store.ListRevokedKeys(ctx, after)
	}, func(key model.OldVersion) error {
		if err := step.cluster.DeleteOldVersion(ctx, key); err != nil {
			return err
		}
		return step.store.DeleteRevokedKey(ctx, key.KeyID)
	})
}

// deleteOldVersions は、古い版の ConfigMap と Secret を消してから、行を消す。
func (step *CleanupStep) deleteOldVersions(ctx context.Context) error {
	return eachPage(&step.versionsAfter, func(after model.CleanupCursor) (model.CleanupPage, error) {
		return step.store.ListOldVersions(ctx, step.settings.Keep, after)
	}, func(old model.OldVersion) error { return step.deleteOldVersion(ctx, old) })
}

// deleteOldVersion は、1つの古い版を片付ける。
// 行を先に消すと、名前(Spec の指紋から作る)が分からなくなって残るので、行は後にする。間に巻き戻されて行が残ったときは、
// 反映するときに ConfigMap と Secret を作り直す。リーダーが重なると、もう1台が作り直した後に消すことがあるので、
// 消す直前にも確かめて、その間を短くする(起きても、入れ替えが終わるまで毎回作ろうとするので、次の回に戻る)。
func (step *CleanupStep) deleteOldVersion(ctx context.Context, old model.OldVersion) error {
	prunable, err := step.store.Prunable(ctx, old, step.settings.Keep)
	if err != nil || !prunable {
		return err
	}
	if err := step.cluster.DeleteOldVersion(ctx, old); err != nil {
		return err
	}
	deleted, err := step.store.DeleteOldVersion(ctx, old, step.settings.Keep)
	if err != nil {
		return err
	}
	if deleted {
		slog.InfoContext(ctx, "古い版を片付けました", "workload_id", old.Ref.ID.String(), "spec_version", old.Version)
	}
	return nil
}
