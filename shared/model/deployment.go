// Package model は各サービスで共有するデータ構造とエラーを定義する。
// runner、migration、watcher が参照するので、他のパッケージには依存しない。
package model

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// LabelDeploymentID は Kubernetes のリソースに付けるラベルのキー。
// 値は deployments.id で、クラスタと DB の突き合わせに使う。
const LabelDeploymentID = "launchs.org/deployment-id"

// 入力値の上限。
const (
	maxNameLength  = 63  // Kubernetes のラベルに使える長さ
	maxImageLength = 255 // イメージ名の長さ
)

// namePattern は名前に使える形式(英小文字・数字・ハイフン。先頭と末尾は英数字)。
var namePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// デプロイの状態。DB の status カラムに保存する値。
const (
	StatusCreated  = "created"  // Kubernetes に Deployment を作成済み
	StatusDeleting = "deleting" // 削除中(削除し終わると watcher が行を消す)
)

// 層をまたいで判定するエラー。controller はこれを見て HTTP ステータスを決める。
var (
	// ErrInvalidInput は入力値が不正な場合のエラー(400 になる)。
	ErrInvalidInput = errors.New("入力値が不正です")
	// ErrAlreadyExists は同じ名前のデプロイが既に存在する場合のエラー(409 になる)。
	ErrAlreadyExists = errors.New("同じ名前のデプロイが既に存在します")
	// ErrNotFound は指定されたデプロイが無い場合のエラー(404 になる)。
	ErrNotFound = errors.New("デプロイが見つかりません")
	// ErrNotInCluster は DB にはあるのに、対応する Deployment がクラスタに無い場合のエラー(409 になる)。
	ErrNotInCluster = errors.New("クラスタに対応する Deployment がありません")
	// ErrDeleting は削除中のデプロイを変更しようとした場合のエラー(409 になる)。
	ErrDeleting = errors.New("削除中のデプロイは変更できません")
)

// Deployment は起動を指示したコンテナの情報。deployments テーブルの定義も兼ねる。
// `json:"..."` は API の項目名、`gorm:"..."` はカラムの定義。
// 列を変更したら runner/migration を実行すること。
// Namespace と Name は同じ名前の uniqueIndex を付けて、組み合わせで重複できないようにしている。
type Deployment struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`                                                  // NewDeployment が発行する ID(Kubernetes のラベルにも付ける)
	Name      string    `json:"name" gorm:"not null;uniqueIndex:idx_deployments_namespace_name,priority:2"`      // Kubernetes の Deployment 名
	Namespace string    `json:"namespace" gorm:"not null;uniqueIndex:idx_deployments_namespace_name,priority:1"` // 作成先の namespace
	Image     string    `json:"image" gorm:"not null"`                                                           // 起動するコンテナイメージ
	Replicas  int32     `json:"replicas" gorm:"not null"`                                                        // 起動する Pod の数
	Status    string    `json:"status" gorm:"not null"`                                                          // StatusCreated か StatusDeleting
	Pods      PodStatus `json:"pods" gorm:"embedded;embeddedPrefix:pod_"`                                        // Pod の起動状態(watcher が更新する)
	CreatedAt time.Time `json:"createdAt" gorm:"not null"`                                                       // 受付日時(GORM が自動で設定する)
}

// NewDeployment は入力値を検証して Deployment を作成する。
// 新しい Deployment は必ずこの関数で作ること(不正な値を持つ Deployment ができないようにする)。
// 問題があれば ErrInvalidInput を包んだエラーを返す。
func NewDeployment(name, namespace, image string, replicas, maxReplicas int32) (*Deployment, error) {
	// UUID v7 は発行順に並ぶので、主キーのインデックスに向いている
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("ID の発行: %w", err)
	}

	deployment := &Deployment{
		ID:        id,
		Name:      name,
		Namespace: namespace,
		Image:     image,
		Replicas:  replicas,
		Status:    StatusCreated,
		// 起動の指示を出しただけなので、Pod の状態はまだ分からない
		Pods: PodStatus{State: PodStateUnknown},
	}
	if err := deployment.validate(maxReplicas); err != nil {
		return nil, err
	}
	return deployment, nil
}

// Scale はレプリカ数を変更する。0 を指定すると Pod をすべて停止する(Deployment は残る)。
// 値が不正な場合は ErrInvalidInput を包んだエラーを返し、レプリカ数は変えない。
func (deployment *Deployment) Scale(replicas, maxReplicas int32) error {
	if deployment.Status == StatusDeleting {
		return ErrDeleting
	}
	if err := validateReplicas(replicas, 0, maxReplicas); err != nil {
		return err
	}
	deployment.Replicas = replicas
	return nil
}

// MarkDeleting は削除中にする。既に削除中でも成功する(削除の指示は再送できる)。
func (deployment *Deployment) MarkDeleting() {
	deployment.Status = StatusDeleting
}

// validate は自分の持つ値がすべて正しいかを確認する。
func (deployment *Deployment) validate(maxReplicas int32) error {
	if err := deployment.validateName(); err != nil {
		return err
	}
	if err := deployment.validateImage(); err != nil {
		return err
	}
	// 起動するときは 1 個以上必要
	return validateReplicas(deployment.Replicas, 1, maxReplicas)
}

// validateName は名前を確認する。
// 名前は Kubernetes のラベルにも使うので DNS ラベルの規則に合わせる。
func (deployment *Deployment) validateName() error {
	if len(deployment.Name) > maxNameLength || !namePattern.MatchString(deployment.Name) {
		return fmt.Errorf("%w: name は英小文字・数字・ハイフンで %d 文字以内にしてください", ErrInvalidInput, maxNameLength)
	}
	return nil
}

// validateImage はイメージ名を確認する。
// 明らかにおかしいものだけ弾く(存在するかは Kubernetes が pull 時に確認する)。
func (deployment *Deployment) validateImage() error {
	if deployment.Image == "" || len(deployment.Image) > maxImageLength || strings.ContainsFunc(deployment.Image, unicode.IsSpace) {
		return fmt.Errorf("%w: image は空白を含まない %d 文字以内で指定してください", ErrInvalidInput, maxImageLength)
	}
	return nil
}

// validateReplicas はレプリカ数を確認する。
// 指定ミスでクラスタのリソースを使い切らないように上限を設ける。
func validateReplicas(replicas, minReplicas, maxReplicas int32) error {
	if replicas < minReplicas || replicas > maxReplicas {
		return fmt.Errorf("%w: replicas は %d から %d の範囲で指定してください", ErrInvalidInput, minReplicas, maxReplicas)
	}
	return nil
}

// CreateDeploymentRequest はデプロイ作成 API のリクエストボディ。
type CreateDeploymentRequest struct {
	Name     string `json:"name"`     // Deployment 名
	Image    string `json:"image"`    // コンテナイメージ
	Replicas int32  `json:"replicas"` // レプリカ数
}

// ScaleDeploymentRequest はスケーリング API のリクエストボディ。
type ScaleDeploymentRequest struct {
	// 変更後のレプリカ数。
	// 未指定と 0(停止)を区別するためにポインタにしている。
	Replicas *int32 `json:"replicas"`
}
