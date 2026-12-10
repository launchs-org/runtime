package cluster

import (
	"context"
	"errors"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

// TestExists はキャッシュと API の組み合わせで、正しく「有る / 無い」を答えることを確認する。
// 「無い」と答えると watcher が行を消すので、キャッシュが遅れていても誤って「無い」と答えないことが大事。
func TestExists(test *testing.T) {
	deployment := testDeployment(1)
	own := kubeDeployment(deployment, deployment.ID.String(), 1)
	other := kubeDeployment(deployment, "other-id", 1) // 同じ名前で作り直された別物

	// テストケースの一覧
	testCases := []struct {
		name         string           // ケース名
		cached       []runtime.Object // キャッシュの中身
		inAPI        []runtime.Object // API の中身
		wantExists   bool             // 期待する答え
		wantAPICalls int              // API を呼んだ回数
	}{
		{name: "キャッシュにあれば API を呼ばない", cached: []runtime.Object{own}, inAPI: []runtime.Object{own}, wantExists: true},
		{name: "キャッシュが遅れていても API にあれば有る", inAPI: []runtime.Object{own}, wantExists: true, wantAPICalls: 1},
		{name: "どちらにも無ければ無い", wantExists: false, wantAPICalls: 1},
		{name: "ID が違えば無い", cached: []runtime.Object{other}, inAPI: []runtime.Object{other}, wantExists: false, wantAPICalls: 1},
		{name: "キャッシュが古くても API で ID を確かめる", cached: []runtime.Object{other}, inAPI: []runtime.Object{own}, wantExists: true, wantAPICalls: 1},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			client, clientset := testClient(subTest, testCase.cached, testCase.inAPI)

			exists, err := client.Exists(context.Background(), deployment)

			if err != nil || exists != testCase.wantExists || apiCalls(clientset) != testCase.wantAPICalls {
				subTest.Fatalf("err = %v, exists = %v, apiCalls = %d", err, exists, apiCalls(clientset))
			}
		})
	}
}

// TestExistsAPIError は、キャッシュに無く API も失敗した場合に「無い」と答えずエラーを返すことを確認する。
func TestExistsAPIError(test *testing.T) {
	client, clientset := testClient(test, nil, nil)
	apiErr := errors.New("connection refused")
	clientset.PrependReactor("get", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apiErr
	})

	exists, err := client.Exists(context.Background(), testDeployment(1))

	if !errors.Is(err, apiErr) || exists {
		test.Fatalf("err = %v, exists = %v", err, exists)
	}
}
