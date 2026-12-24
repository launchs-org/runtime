package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/launchs-org/reconciler/workload/model"
)

// cleanupPages は、1回に見るページの数。溜まっていても、ほかの反映を長く止めないため。残りは次の回に続きから見る。
const cleanupPages = 10

// VersionCleanupStore は、古い版と鍵の片付けに使う DB の読み書き(repository が満たす)。
type VersionCleanupStore interface {
	ListOldVersions(ctx context.Context, keep int, after model.CleanupCursor) (model.CleanupPage, error)
	ListRevokedKeys(ctx context.Context, after model.CleanupCursor) (model.CleanupPage, error)
	// Prunable は、版を、今も片付けてよいかを返す。
	Prunable(ctx context.Context, old model.OldVersion, keep int) (bool, error)
	// DeleteOldVersion は、版の行を消す。その間に今の版に戻っていれば false。
	DeleteOldVersion(ctx context.Context, old model.OldVersion, keep int) (bool, error)
	DeleteRevokedKey(ctx context.Context, keyID string) error
}

// VersionCleanupCluster は、古い版と鍵の片付けに使う Kubernetes の操作(cluster が満たす)。
type VersionCleanupCluster interface {
	DeleteOldVersion(ctx context.Context, old model.OldVersion) error
}

// VersionCleanup は、古い版の ConfigMap と Secret と、使えなくなった鍵を片付ける。いつ片付けるかは、呼ぶ側(片付けの Step)が決める。
type VersionCleanup struct {
	store   VersionCleanupStore
	cluster VersionCleanupCluster
	keep    int // 残す版の数(番号の大きい方から)
	// どこまで見たか。失敗し続けるものがあっても、後ろのものへ進めるように、回をまたいで持つ
	versionsAfter, keysAfter model.CleanupCursor
}

// NewVersionCleanup は VersionCleanup を作る。
func NewVersionCleanup(store VersionCleanupStore, cluster VersionCleanupCluster, keep int) *VersionCleanup {
	return &VersionCleanup{store: store, cluster: cluster, keep: keep}
}

// Clean は、鍵、版の順に片付ける。鍵の行が残っている版は片付けられないため。1つの失敗で、他を止めない。
func (cleanup *VersionCleanup) Clean(ctx context.Context) error {
	return errors.Join(cleanup.deleteRevokedKeys(ctx), cleanup.deleteOldVersions(ctx))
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
func (cleanup *VersionCleanup) deleteRevokedKeys(ctx context.Context) error {
	return eachPage(&cleanup.keysAfter, func(after model.CleanupCursor) (model.CleanupPage, error) {
		return cleanup.store.ListRevokedKeys(ctx, after)
	}, func(key model.OldVersion) error {
		if err := cleanup.cluster.DeleteOldVersion(ctx, key); err != nil {
			return err
		}
		return cleanup.store.DeleteRevokedKey(ctx, key.KeyID)
	})
}

// deleteOldVersions は、古い版の ConfigMap と Secret を消してから、行を消す。
func (cleanup *VersionCleanup) deleteOldVersions(ctx context.Context) error {
	return eachPage(&cleanup.versionsAfter, func(after model.CleanupCursor) (model.CleanupPage, error) {
		return cleanup.store.ListOldVersions(ctx, cleanup.keep, after)
	}, func(old model.OldVersion) error { return cleanup.deleteOldVersion(ctx, old) })
}

// deleteOldVersion は、1つの古い版を片付ける。
// 行を先に消すと、名前(Spec の指紋から作る)が分からなくなって残るので、行は後にする。間に巻き戻されて行が残ったときは、
// 反映するときに ConfigMap と Secret を作り直す。リーダーが重なると、もう1台が作り直した後に消すことがあるので、
// 消す直前にも確かめて、その間を短くする(起きても、入れ替えが終わるまで毎回作ろうとするので、次の回に戻る)。
func (cleanup *VersionCleanup) deleteOldVersion(ctx context.Context, old model.OldVersion) error {
	prunable, err := cleanup.store.Prunable(ctx, old, cleanup.keep)
	if err != nil || !prunable {
		return err
	}
	if err := cleanup.cluster.DeleteOldVersion(ctx, old); err != nil {
		return err
	}
	deleted, err := cleanup.store.DeleteOldVersion(ctx, old, cleanup.keep)
	if err != nil {
		return err
	}
	if deleted {
		slog.InfoContext(ctx, "古い版を片付けました", "workload_id", old.Ref.ID.String(), "spec_version", old.Version)
	}
	return nil
}
