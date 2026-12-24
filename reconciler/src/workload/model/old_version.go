package model

// OldVersion は、片付ける古い版か、使えなくなった鍵。名前を組み立てるのに要る値だけを持つ。
type OldVersion struct {
	Ref         WorkloadRef
	Version     int
	Fingerprint string
	KeyID       string // 空なら版の ConfigMap と Secret、あれば、その鍵の Secret だけ
}

// CleanupCursor は、一覧をどこまで見たか。ゼロ値は最初から。
type CleanupCursor struct {
	WorkloadID string
	Version    int
	KeyID      string
}

// CleanupPage は、片付けるものの一覧の1ページ。
type CleanupPage struct {
	Items []OldVersion
	Next  CleanupCursor // 続きの位置。最後まで見たらゼロ値(次は最初から)
}

// Workload は、ConfigMap と Secret の名前を組み立てるための、最小の Workload を返す。
func (old OldVersion) Workload() Workload {
	return Workload{ID: old.Ref.ID, TenantID: old.Ref.TenantID, Name: old.Ref.Name, Spec: Spec{Version: old.Version, Fingerprint: old.Fingerprint}}
}

// Key は、片付ける鍵を返す。版の片付けなら nil。
func (old OldVersion) Key() *APIKey {
	if old.KeyID == "" {
		return nil
	}
	return &APIKey{ID: old.KeyID}
}
