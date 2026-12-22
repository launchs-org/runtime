package model

// LabelAPIAccess は、実行基盤の API を呼べる版の Pod に付けるラベル。通信の制限(NetworkPolicy)の例外を、この Pod だけに効かせる。
const LabelAPIAccess = "launchs.org/api-access"

// APIAccessValue は LabelAPIAccess の値。
const APIAccessValue = "true"
