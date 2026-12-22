// Package database は PostgreSQL への接続と、サービスで共通の DB の処理
// (リーダーの選出、クラスタの確認)を持つ。
package database

import (
	"database/sql"
	"fmt"
	"net/url"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// sessionParameters は接続ごとに PostgreSQL に設定する値。接続文字列で指定されていなければ足す。
//
// リーダー(reconciler と watcher)が止まったりネットワークが切れたりしたとき、
// PostgreSQL がそれに気づくまで、古いリーダーのロックが残り、新しいリーダーを選べない。
// また、古いリーダーと新しいリーダーが同時に動く時間も長くなる。
// そこで、切断に早く気づくための値を付ける(concepts.md の「状態の合わせ方」)。
func sessionParameters() map[string]string {
	return map[string]string{
		// トランザクションの途中で止まった接続を、30 秒で切る(行ロックを持ったまま残らないようにする)
		"idle_in_transaction_session_timeout": "30s",
		// 相手からの応答が無い接続を、10 秒 + 5 秒 × 3 回 = 約 25 秒で切れたとみなす
		"tcp_keepalives_idle":     "10",
		"tcp_keepalives_interval": "5",
		"tcp_keepalives_count":    "3",
	}
}

// Option は、Open の追加の設定。
type Option func(*sql.DB)

// WithMaxOpenConns は、同時につなぐ接続の数の上限を決める。
// 上限が無いと、サービスを何台も動かしたときや、止まった後の一斉の送り直しで、共用の PostgreSQL の接続(max_connections)を使い切るため。
func WithMaxOpenConns(limit int) Option {
	return func(pool *sql.DB) { pool.SetMaxOpenConns(limit) }
}

// Open は GORM で PostgreSQL に接続する。
// テーブルの作成はここでは行わない(migrate が番号付きの SQL で行う)。
func Open(databaseURL string, options ...Option) (*gorm.DB, error) {
	withParameters, err := addSessionParameters(databaseURL)
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(postgres.Open(withParameters), &gorm.Config{
		// 一意制約違反などを gorm.ErrDuplicatedKey のような共通のエラーに変換する
		TranslateError: true,
		// エラーは呼び出し元でログに出すので、GORM 自体のログは止める
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	if len(options) > 0 {
		pool, err := db.DB()
		if err != nil {
			return nil, fmt.Errorf("コネクションプールの取得: %w", err)
		}
		for _, option := range options {
			option(pool)
		}
	}
	return db, nil
}

// addSessionParameters は接続文字列(URL の形)に、接続ごとの設定を足す。
// 接続ドライバー(pgx)は、知らない URL のパラメーターを PostgreSQL の設定として送る。
// 利用者が接続文字列で同じ値を指定していれば、そちらを優先する。
func addSessionParameters(databaseURL string) (string, error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		// 接続文字列にはパスワードが入るので、エラーに元の文字列を含めない
		return "", fmt.Errorf("DATABASE_URL を URL として読めません")
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return "", fmt.Errorf("DATABASE_URL は postgres:// で始めてください")
	}
	query := parsed.Query()
	for key, value := range sessionParameters() {
		if query.Get(key) == "" {
			query.Set(key, value)
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
