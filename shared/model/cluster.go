// Package model はサービスで共有するモデル(DB の行と、それに付く決まり)を持つ。
package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// クラスタの確認で返すエラー。呼び出し元は errors.Is で見分ける。
var (
	// ErrClusterNotRecorded は DB にクラスタの ID がまだ無いことを表す(migrate がまだ動いていない)。
	ErrClusterNotRecorded = errors.New("DB にクラスタの ID が記録されていません(先に migrate を実行してください)")
	// ErrClusterMismatch は DB に記録したクラスタと、今つないでいるクラスタが違うことを表す。
	ErrClusterMismatch = errors.New("DB に記録したクラスタと、接続先のクラスタが違います")
)

// clusterRowID は cluster テーブルの唯一の行の ID。テーブルの CHECK 制約でも 1 に限っている。
const clusterRowID = 1

// Cluster は DB とクラスタの取り違えを防ぐための記録(cluster テーブルの1行)。
// 違うクラスタに DB をつなぐと、reconciler が「DB に無いもの」として全部を消してしまうため、
// 初めて migrate が動いたときのクラスタの ID を残し、以後はそれと比べる。
type Cluster struct {
	ID         int16     `gorm:"column:id;primaryKey"`
	ClusterUID string    `gorm:"column:cluster_uid"`
	RecordedAt time.Time `gorm:"column:recorded_at"`
}

// TableName は GORM に使うテーブル名を教える(既定の複数形 clusters にしないため)。
func (Cluster) TableName() string {
	return "cluster"
}

// NewCluster は記録するクラスタを作る。ID が空なら記録しても比べられないので断る。
func NewCluster(clusterUID string, recordedAt time.Time) (Cluster, error) {
	if strings.TrimSpace(clusterUID) == "" {
		return Cluster{}, errors.New("クラスタの ID が空です")
	}
	return Cluster{ID: clusterRowID, ClusterUID: clusterUID, RecordedAt: recordedAt}, nil
}

// Verify は今つないでいるクラスタが、記録したクラスタと同じかを確かめる。
func (cluster Cluster) Verify(actualUID string) error {
	if cluster.ClusterUID != actualUID {
		// どちらの ID かをログで追えるように、両方を入れる
		return fmt.Errorf("%w(記録: %s、接続先: %s)", ErrClusterMismatch, cluster.ClusterUID, actualUID)
	}
	return nil
}
