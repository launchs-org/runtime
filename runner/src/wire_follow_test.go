package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestWire_IsFollow は、追尾の呼び出しの見分け方を確かめる。
func TestWire_IsFollow(test *testing.T) {
	cases := map[string]bool{
		"/api/v1/workloads/x/logs?follow=true":  true,
		"/api/v1/workloads/x/logs":              false,
		"/api/v1/workloads/x/specs?follow=true": false,
		"/api/v1/tenants/x/logs?follow=true":    false,
	}
	for path, want := range cases {
		if got := isFollow(httptest.NewRequestWithContext(test.Context(), http.MethodGet, path, nil)); got != want {
			test.Errorf("%s は %v のはずが %v でした", path, want, got)
		}
	}
}
