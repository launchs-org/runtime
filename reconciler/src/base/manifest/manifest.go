// Package manifest は、2つ以上の機能が同じにする、Kubernetes に送るものの組み立てと比べ方を持つ。Kubernetes とは通信しない。
package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
)

// Hash は、Kubernetes に送る manifest のハッシュを返す(注釈 launchs.org/manifest-hash に書く)。
// Kubernetes が書き足す既定値に影響されず、作り方が変わったかだけを比べられる。
// 注釈を付ける前の manifest から作るので、注釈そのものは含まれない。
func Hash(manifest any) (string, error) {
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return "", fmt.Errorf("manifest の JSON 化: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// WithHash は、manifest のハッシュを注釈に書いたメタ情報を返す(元の manifest は変えない)。
func WithHash(meta metav1.ObjectMeta, hash string) metav1.ObjectMeta {
	annotated := *meta.DeepCopy()
	annotated.Annotations = map[string]string{sharedmodel.AnnotationManifestHash: hash}
	return annotated
}

// MergeMeta は、あるべき姿のラベルと注釈を、今あるものに重ねる。
// Kubernetes が付けたラベル(kubernetes.io/metadata.name など)を消さないよう、置き換えずに重ねる。
func MergeMeta(existing *metav1.ObjectMeta, desired metav1.ObjectMeta) {
	if existing.Labels == nil {
		existing.Labels = map[string]string{}
	}
	if existing.Annotations == nil {
		existing.Annotations = map[string]string{}
	}
	maps.Copy(existing.Labels, desired.Labels)
	maps.Copy(existing.Annotations, desired.Annotations)
}

// LabelsContain は、今のラベルに、あるべきラベルがすべて、同じ値であるかを返す(Kubernetes が足したラベルは気にしない)。
func LabelsContain(actual, wanted map[string]string) bool {
	for key, value := range wanted {
		if actual[key] != value {
			return false
		}
	}
	return true
}
