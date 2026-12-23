package model

import (
	"errors"
	"testing"
)

// TestWorkload_RoutedPorts は、Route が使っているポートが無くなるか http でなくなるときに断ることを確かめる。
func TestWorkload_RoutedPorts(test *testing.T) {
	ports := []PortRecord{{Name: "web", Port: 80, Protocol: "http"}, {Name: "db", Port: 81, Protocol: "tcp"}}
	if err := CheckRoutedPorts([]string{"web"}, ports); err != nil {
		test.Errorf("ポートが残っていれば通るはずが %v でした", err)
	}
	if err := CheckRoutedPorts([]string{"web", "db"}, ports); !errors.Is(err, ErrPortUsedByRoute) {
		test.Errorf("http でなくなったら ErrPortUsedByRoute のはずが %v でした", err)
	}
	if err := CheckRoutedPorts([]string{"none"}, ports); !errors.Is(err, ErrPortUsedByRoute) {
		test.Errorf("無くなったら ErrPortUsedByRoute のはずが %v でした", err)
	}
}
