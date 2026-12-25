package kube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"k8s.io/client-go/rest"
)

// NodeTLS は、ノードの kubelet に直接つなぐときの、証明書の確かめ方。
type NodeTLS struct {
	CAFile   string // kubelet の証明書を確かめる CA。空なら、API サーバーと同じ CA を使う
	Insecure bool   // 証明書を確かめない。なりすましたノードに認証情報が渡りうるので、検証用のクラスタだけで使う
}

// kubeletPort は、kubelet が待ち受けるポート(Kubernetes の既定)。
const kubeletPort = "10250"

// maxNodeResponseBytes は、1 つのノードの応答を読む上限。1 ノードの Pod は 100 ほどで、1 つ 5 KB ほど。
const maxNodeResponseBytes = 16 << 20

// NodeReader は、各ノードの kubelet を直接読む。
type NodeReader struct {
	http *http.Client
	port string
}

// NewNodeReader は、API サーバーと同じ認証情報で、ノードの kubelet を読む NodeReader を作る。timeout は、1 つのノードを待つ上限。
// API サーバーの中継(nodes/proxy)を使わないのは、その権限があると、どのコンテナの中でもコマンドを実行できるため。
func (client *Client) NewNodeReader(tls NodeTLS, timeout time.Duration) (*NodeReader, error) {
	if client.config == nil {
		return nil, errors.New("接続の設定が無いので、ノードにつなげません")
	}
	config := rest.CopyConfig(client.config)
	config.ServerName = "" // API サーバーの名前で、ノードの証明書を確かめないため
	// API サーバーの証明書を確かめない設定でも、ノードは、ここで決めたとおりに確かめる(黙って引き継がない)
	config.Insecure = tls.Insecure
	switch {
	case tls.Insecure:
		config.CAFile, config.CAData = "", nil
	case tls.CAFile != "":
		config.CAFile, config.CAData = tls.CAFile, nil
	}
	transport, err := rest.TransportFor(config)
	if err != nil {
		return nil, fmt.Errorf("ノードへの接続の準備: %w", err)
	}
	return &NodeReader{http: &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: refuseRedirect}, port: kubeletPort}, nil
}

// refuseRedirect は、転送の指示に従わない。従うと、転送先にも認証情報を送ってしまうため。
func refuseRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// ReadNode は、住所 address のノードの kubelet から、path の応答を読む。200 でなければエラー。
func (reader *NodeReader) ReadNode(ctx context.Context, address, path string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+net.JoinHostPort(address, reader.port)+path, nil)
	if err != nil {
		return nil, fmt.Errorf("要求の作成: %w", err)
	}
	response, err := reader.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("kubelet への接続: %w", err)
	}
	defer func() { _ = response.Body.Close() }() // 読み終わった後の後片付けで、失敗しても打つ手が無い
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kubelet が %d を返しました", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxNodeResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("kubelet の応答の受け取り: %w", err)
	}
	return body, nil
}
