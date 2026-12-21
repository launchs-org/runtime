package database

import (
	"net/url"
	"testing"
)

func TestDatabase_AddSessionParameters(test *testing.T) {
	test.Run("足りない設定を足す", func(test *testing.T) {
		result, err := addSessionParameters("postgres://user:pass@db:5432/launchs?sslmode=disable")
		if err != nil {
			test.Fatal(err)
		}
		parsed, err := url.Parse(result)
		if err != nil {
			test.Fatal(err)
		}
		query := parsed.Query()
		for key, value := range sessionParameters() {
			if query.Get(key) != value {
				test.Errorf("%s は %q のはずが %q でした", key, value, query.Get(key))
			}
		}
		if query.Get("sslmode") != "disable" {
			test.Error("元の設定(sslmode)が消えました")
		}
		if parsed.User.Username() != "user" || parsed.Path != "/launchs" {
			test.Errorf("接続先が変わりました: %s", result)
		}
	})

	test.Run("指定済みの設定は上書きしない", func(test *testing.T) {
		result, err := addSessionParameters("postgres://db/launchs?idle_in_transaction_session_timeout=5s")
		if err != nil {
			test.Fatal(err)
		}
		parsed, _ := url.Parse(result)
		if got := parsed.Query().Get("idle_in_transaction_session_timeout"); got != "5s" {
			test.Errorf("指定した 5s のはずが %q でした", got)
		}
	})

	test.Run("postgres の URL でなければ断る", func(test *testing.T) {
		for _, input := range []string{"host=db user=runner", "mysql://db/launchs"} {
			if _, err := addSessionParameters(input); err == nil {
				test.Errorf("%q は断るはずが通りました", input)
			}
		}
	})
}
