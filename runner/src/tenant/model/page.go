package model

// TenantPage は、Tenant の一覧の1ページ分。
type TenantPage struct {
	Items      []Tenant
	NextCursor string // 次のページを取るときに渡す。最後なら空
}
