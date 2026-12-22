package model

// RouteID は、Route の ID(UUID v7)。
type RouteID string

// String は ID の文字列を返す。
func (id RouteID) String() string {
	return string(id)
}

// ObjectName は、Kubernetes 側のものの名前を返す。Route は名前を持たないので、ID から作る。
func (id RouteID) ObjectName() string {
	return "r-" + string(id)
}

// OwnedBy は、Kubernetes のものの印が、実行基盤が作った、この Route のものを示すかを返す。
func (id RouteID) OwnedBy(labels map[string]string) bool {
	return labels[LabelManagedBy] == ManagedByValue && labels[LabelRouteID] == id.String()
}
