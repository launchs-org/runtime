package controller

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestRefusalWarner_Refused は、断ったことの警告が、最初は出て、1 分の間は出ず、1 分後に、その間の数をまとめて出ることを確かめる。
func TestRefusalWarner_Refused(test *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	test.Cleanup(func() { slog.SetDefault(previous) })

	current := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	warner := NewRefusalWarner(func() time.Time { return current })
	warner.Refused(context.Background(), http.StatusUnauthorized)
	if strings.Count(logged.String(), "断りました") != 1 || !strings.Contains(logged.String(), `"unauthorized_401":1`) {
		test.Fatalf("最初の 1 件は、すぐ警告に出るはずが %q でした", logged.String())
	}
	for range 5 {
		current = current.Add(5 * time.Second)
		warner.Refused(context.Background(), http.StatusUnauthorized)
	}
	warner.Refused(context.Background(), http.StatusServiceUnavailable)
	if strings.Count(logged.String(), "断りました") != 1 {
		test.Fatalf("1 分の間は警告を出さないはずが %q でした", logged.String())
	}
	current = current.Add(time.Minute)
	warner.Refused(context.Background(), http.StatusBadRequest)
	if strings.Count(logged.String(), "断りました") != 2 || !strings.Contains(logged.String(), `"unauthorized_401":5`) ||
		!strings.Contains(logged.String(), `"unavailable_503":1`) || !strings.Contains(logged.String(), `"bad_request_400":1`) {
		test.Errorf("1 分後に、その間の数をまとめて出すはずが %q でした", logged.String())
	}
}
