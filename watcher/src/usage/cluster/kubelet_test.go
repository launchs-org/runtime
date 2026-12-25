package cluster

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/usage/model"
)

const workloadID = "0190a1b2-0000-7000-8000-0000000000a1"

// summaryBody は、本物の kubelet の応答を短くしたもの。uid-a が実行基盤の Instance、uid-x は知らない Pod、uid-new は測られる前。
const summaryBody = `{"node":{"nodeName":"n"},"pods":[
 {"podRef":{"name":"web","namespace":"t-1","uid":"uid-a"},"containers":[{"name":"app","cpu":{"time":"2026-12-25T06:46:37Z","usageNanoCores":264074,"usageCoreNanoSeconds":2452943000},
  "memory":{"time":"2026-12-25T06:46:37Z","usageBytes":120897536,"workingSetBytes":120291328}}],"network":{"name":"eth0","rxBytes":7886,"txBytes":1410}},
 {"podRef":{"name":"other","namespace":"kube-system","uid":"uid-x"},"containers":[{"cpu":{"time":"2026-12-25T06:46:37Z","usageCoreNanoSeconds":1},"memory":{"workingSetBytes":1}}]},
 {"podRef":{"name":"new","namespace":"t-1","uid":"uid-new"},"containers":[{"name":"app"}]}]}`

// podOn は、ノード address で動く Pod を作る。
func podOn(address, name, uid string, labels map[string]string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "t-1", UID: types.UID(uid), Labels: labels},
		Status:     corev1.PodStatus{HostIP: address, Phase: corev1.PodRunning},
	}
}

// fakeNodes は、住所ごとに決めた応答を返す NodeReader の偽物。無い住所は、応えないノードとして失敗する。
type fakeNodes map[string]string

func (fake fakeNodes) ReadNode(_ context.Context, address, path string) ([]byte, error) {
	body, known := fake[address]
	if !known || path != "/stats/summary" {
		return nil, errors.New("応えません")
	}
	return []byte(body), nil
}

// TestKubelet_ReadUsage は、実行基盤の Instance の分だけを読み、読めないノードがあっても、ほかのノードの分は返すことを確かめる。
func TestKubelet_ReadUsage(test *testing.T) {
	marked := map[string]string{sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, sharedmodel.LabelWorkloadID: workloadID}
	cases := []struct {
		name    string
		nodes   fakeNodes
		pods    []runtime.Object
		count   int
		wantErr string
	}{
		// 127.0.0.3 には印の無い Pod しか無いので、問い合わせない(問い合わせれば失敗する)
		{name: "実行基盤の Instance だけを読む", nodes: fakeNodes{"127.0.0.1": summaryBody}, count: 1},
		{name: "壊れた応答はエラー", nodes: fakeNodes{"127.0.0.1": `{"pods":`}, wantErr: "127.0.0.1"},
		{name: "応えないノードがあっても、ほかのノードの分は返す", nodes: fakeNodes{"127.0.0.1": summaryBody}, count: 1, wantErr: "127.0.0.2",
			pods: []runtime.Object{podOn("127.0.0.2", "web-2", "uid-b", marked)}},
	}
	want := model.Reading{
		WorkloadID: workloadID, Instance: "web-1", At: time.Date(2026, 12, 25, 6, 46, 37, 0, time.UTC), CPUNanos: 2452943000, MemoryBytes: 120291328,
		Network: &model.Counters{ReceivedBytes: 7886, SentBytes: 1410},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			pods := append([]runtime.Object{
				podOn("127.0.0.1", "web-1", "uid-a", marked), podOn("127.0.0.1", "web-new", "uid-new", marked), podOn("127.0.0.3", "stranger", "uid-x", nil),
			}, testCase.pods...)
			readings, err := NewKubelet(kube.NewClientFromClientset(fake.NewSimpleClientset(pods...), "test"), testCase.nodes).ReadUsage(test.Context())
			if (err == nil) != (testCase.wantErr == "") || (err != nil && !strings.Contains(err.Error(), testCase.wantErr)) {
				test.Fatalf("エラーは %q を含むはずが %v でした", testCase.wantErr, err)
			}
			if len(readings) != testCase.count || (testCase.count == 1 && !reflect.DeepEqual(readings[0], want)) {
				test.Errorf("%d 件のはずが %+v でした", testCase.count, readings)
			}
		})
	}
}
