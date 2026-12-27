package model

import (
	"crypto/subtle"
	"slices"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/shared/secret"
)

// SameContent は、2つの Spec の中身が同じかを返す。版、作った時刻、送られたままのイメージの書き方(タグ)は比べない。
// 比べるのは、digest に固定したイメージ、command、args、env、files、ports、資源、ヘルスチェック、mounts、api_permissions、image_pull_auth、止めるときの猶予、反映を待つ時間。
//
//   - env、files、ports、mounts、api_permissions は、並び順だけが違っても同じ(PaaS が順番を変えて送っただけで、新しい版ができて再起動しないようにするため)。
//   - command と args は順番に意味があるので、順番が違えば違う。
//   - 秘密の値は、値と secret の印の両方を比べる。秘密の印だけが違う中身は、Kubernetes の置き場所(Secret か ConfigMap)が違うので別の中身。
//   - 省いた項目と既定値を明示した項目は、作るときに既定値が入るので、ここでは同じになっている。
//   - ヘルスチェックは、実際に使う確認どうしを比べる(readiness を省いた Spec と、省いたときの確認を明示した Spec は同じ)。
//
// 秘密の値が復号してある Spec どうしで呼ぶ(RestoreSpecWithSecrets)。復号していない Spec の秘密の値は空なので、比べても意味が無い。
func (spec Spec) SameContent(other Spec) bool {
	return spec.sameWith(other, true)
}

// SameNonSecret は、秘密の値の中身を除いて、2つの Spec が同じかを返す(秘密の項目は、名前と secret の印だけを比べる)。
// 復号していない Spec でも比べられる。これで違えば、秘密の値を復号しなくても「違う中身」と決まるので、
// 復号できない(鍵を失った)今の版でも、違う中身のデプロイが、復号の失敗の警告なしに通るようにするため。
func (spec Spec) SameNonSecret(other Spec) bool {
	return spec.sameWith(other, false)
}

// sameWith は、SameContent と SameNonSecret の本体。secrets が true なら、秘密の値の中身も比べる。
func (spec Spec) sameWith(other Spec, secrets bool) bool {
	return spec.digest == other.digest &&
		sameStrings(spec.command, other.command) && sameStrings(spec.args, other.args) &&
		spec.resources == other.resources &&
		spec.stopGraceSeconds == other.stopGraceSeconds && spec.deployTimeoutSeconds == other.deployTimeoutSeconds &&
		samePorts(spec.ports, other.ports) && sameHealthCheck(spec, other) &&
		sameMounts(spec.mounts, other.mounts) && auth.SamePermissions(spec.permissions, other.permissions) &&
		samePullAuth(spec.pullAuth, other.pullAuth, secrets) &&
		sameEnv(spec.env, other.env, secrets) && sameFiles(spec.files, other.files, secrets)
}

// sameStrings は、順番まで同じかを返す。省いた(nil)と空の配列は、どちらも「指定なし」なので同じ。
func sameStrings(left, right []string) bool {
	return slices.Equal(left, right)
}

// sameValue は、2つの値が同じかを、一定の時間で比べる。秘密の値の比べ方で、途中までの一致の長さが時間に出ないようにするため。
func sameValue(left, right secret.Value) bool {
	return subtle.ConstantTimeCompare([]byte(left.Reveal()), []byte(right.Reveal())) == 1
}

// sameEnv は、環境変数の一覧が、並び順を無視して同じかを返す。name は一覧の中で一意(作るときに確かめている)。
// secrets が false なら、秘密の項目の値は比べない。
func sameEnv(left, right []EnvVar, secrets bool) bool {
	if len(left) != len(right) {
		return false
	}
	byName := make(map[string]EnvVar, len(right))
	for _, env := range right {
		byName[env.name] = env
	}
	for _, env := range left {
		found, ok := byName[env.name]
		if !ok || found.secret != env.secret || ((secrets || !env.secret) && !sameValue(found.value, env.value)) {
			return false
		}
	}
	return true
}

// sameFiles は、ファイルの一覧が、並び順を無視して同じかを返す。path は一覧の中で一意。secrets の扱いは sameEnv と同じ。
func sameFiles(left, right []File, secrets bool) bool {
	if len(left) != len(right) {
		return false
	}
	byPath := make(map[string]File, len(right))
	for _, file := range right {
		byPath[file.path] = file
	}
	for _, file := range left {
		found, ok := byPath[file.path]
		if !ok || found.secret != file.secret || ((secrets || !file.secret) && !sameValue(found.content, file.content)) {
			return false
		}
	}
	return true
}

// samePorts は、ポートの一覧が、並び順を無視して同じかを返す。name は一覧の中で一意。
func samePorts(left, right []Port) bool {
	if len(left) != len(right) {
		return false
	}
	byName := make(map[Name]Port, len(right))
	for _, port := range right {
		byName[port.name] = port
	}
	for _, port := range left {
		if found, ok := byName[port.name]; !ok || found != port {
			return false
		}
	}
	return true
}
