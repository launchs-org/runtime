package model

import sharedmodel "github.com/launchs-org/shared/model"

// newProfile は、profile を確かめる。job だけが指定できる。
// 長く動き続ける Workload に緩めた権限を渡さないのは、外から通信を受ける利用者のアプリが乗っ取られたときに、
// ノードのカーネルへの攻撃の面が広がるため。
// PaaS の鍵だけが指定できることは、Spec を受け取る API(作成、デプロイ)が PaaS の鍵だけなので、ここでは確かめない。
func newProfile(list *problemList, field, raw string, kind sharedmodel.WorkloadType) sharedmodel.Profile {
	switch profile := sharedmodel.Profile(raw); {
	case profile == sharedmodel.ProfileNone:
		return profile
	case profile != sharedmodel.ProfileRootlessBuild:
		list.Add(field, "rootless_build だけを指定できます")
	case kind != sharedmodel.WorkloadTypeJob:
		list.Add(field, "long_running では使えません(job だけの項目です)")
	default:
		return profile
	}
	return sharedmodel.ProfileNone
}

// Profile は、Pod の権限の組を返す。指定が無ければ空。
func (spec Spec) Profile() sharedmodel.Profile { return spec.profile }
