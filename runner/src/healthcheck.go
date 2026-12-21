package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

// healthcheckTimeout は、ヘルスチェックが自分の /healthz の応答を待つ上限。
const healthcheckTimeout = 5 * time.Second

// isHealthcheck は、コンテナのヘルスチェック(`runner healthcheck`)として起動されたかを返す。
// distroless のイメージにはシェルも curl も無いので、バイナリ自身にヘルスチェックを持たせる。
func isHealthcheck(args []string) bool {
	return len(args) > 0 && args[0] == "healthcheck"
}

// healthcheck は、動いている自分自身の GET /healthz を呼び、200 が返るかを確かめる。
// /healthz は DB と Kubernetes への接続も確かめるので、どちらかが切れていれば失敗になる。
func healthcheck(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("ADDR を読めません: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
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
