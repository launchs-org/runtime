package model

// Profile は、Spec で選ぶ、Pod の権限の組。指定しなければ、ふつうの権限で動く。
// 自由な securityContext は受け付けず、名前の付いた組だけにする。何が緩むかを実行基盤が決めておくため。
type Profile string

const (
	// ProfileNone は、指定なし。
	ProfileNone Profile = ""
	// ProfileRootlessBuild は、rootless のイメージのビルドに要るシステムコール(user namespace と mount)を許す。job だけ。
	ProfileRootlessBuild Profile = "rootless_build"
)
