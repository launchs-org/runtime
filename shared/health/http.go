// Package health は、コンテナのヘルスチェックの、サービスで共通の部品を持つ。
package health

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

// timeout は、ヘルスチェックが自分の /healthz の応答を待つ上限。
const timeout = 5 * time.Second

// CheckHTTP は、動いている自分自身(待ち受けアドレス addr)の GET /healthz を呼び、200 が返るかを確かめる。
// /healthz は DB など、サービスが頼るものへの接続も確かめるので、どれかが切れていれば失敗になる。
// distroless のイメージにはシェルも curl も無いので、バイナリ自身がこれを呼ぶ。
func CheckHTTP(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("ADDR を読めません: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+"/healthz", http.NoBody)
	if err != nil {
		return fmt.Errorf("リクエストの作成: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("/healthz を呼べません: %w", err)
	}
	defer func() { _ = response.Body.Close() }() // 読み終えた後の後片付けで、失敗しても打つ手が無い
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz が %d を返しました", response.StatusCode)
	}
	return nil
}
