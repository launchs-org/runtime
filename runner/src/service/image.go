package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/launchs-org/runner/model"
)

// resolveImage は、イメージを digest に固定する。
// 書き方の誤りは、registry が API の項目名を知らないので、ここで項目の場所(spec.image)を付けて入力の不正にする。
func resolveImage(ctx context.Context, images ImageResolver, image model.ImageRef) (model.ImageDigest, error) {
	digest, err := images.Resolve(ctx, image)
	if errors.Is(err, model.ErrInvalidImage) {
		return "", model.NewInputError("spec.image", "イメージの書き方が正しくありません")
	}
	if err != nil {
		return "", fmt.Errorf("イメージの digest への固定: %w", err)
	}
	return digest, nil
}
