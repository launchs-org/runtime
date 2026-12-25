package model

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	sharedmodel "github.com/launchs-org/shared/model"
)

// truncationMarker は、長すぎる行を切ったとき、末尾に付ける印。
const truncationMarker = "…(切り詰めました)"

// maxInstanceBytes は、Instance(Pod 名)の長さの上限。Kubernetes の名前の上限(253)と同じ。
const maxInstanceBytes = 253

// 捨てる理由。受け取った1件を捨てるときに、メトリクスの理由の値にもなる。
var (
	// ErrInvalidLabels は、実行基盤のラベルがそろっていない、または ID が UUID でないことを表す。
	ErrInvalidLabels = errors.New("実行基盤のラベルがそろっていないか、ID の形が違います")
	// ErrInvalidStream は、stream が stdout でも stderr でもないことを表す。
	ErrInvalidStream = errors.New("stream は stdout か stderr にしてください")
	// ErrTooOld は、時刻が保存期間より古いことを表す。
	ErrTooOld = errors.New("時刻が保存期間より古いです")
	// ErrMalformed は、1件が読めない形(型が違う、項目が足りない)であることを表す。
	ErrMalformed = errors.New("1件が読めない形です")
)

// DropReason は、1件を捨てた理由を、メトリクスの値にできる固定の文字列にして返す。
// 理由が増えてもメトリクスの種類が際限なく増えないよう、決まった値だけを返す。
func DropReason(err error) string {
	switch {
	case errors.Is(err, ErrInvalidLabels):
		return "invalid_labels"
	case errors.Is(err, ErrInvalidStream):
		return "invalid_stream"
	case errors.Is(err, ErrTooOld):
		return "too_old"
	case errors.Is(err, ErrUnknownRoute):
		return "unknown_route"
	case errors.Is(err, ErrRateLimited):
		return "rate_limited"
	default:
		return "malformed"
	}
}

// RawEntry は、Fluent Bit が送ってくる1件。まだ検証していない値で、model.Entry にしてから使う。
// すべて文字列で受けるのは、型の違う1件で本文の全体が読めなくなるのを避け、1件ずつ捨てられるようにするため。
type RawEntry struct {
	Time        string `json:"time"`
	Stream      string `json:"stream"`
	Message     string `json:"message"`
	Instance    string `json:"instance"`
	ManagedBy   string `json:"managed_by"`
	TenantID    string `json:"tenant_id"`
	WorkloadID  string `json:"workload_id"`
	SpecVersion string `json:"spec_version"`
	// Partial は、続きがある行(CRI の P)なら "true"。Fluent Bit は行をつながずに、この印だけを付けて送る
	Partial string `json:"partial"`
}

// Entry は、検証を通った1行のログ。保存できる値だけを持つ。
type Entry struct {
	Time        time.Time
	TenantID    string
	WorkloadID  string
	Instance    string
	SpecVersion int
	Stream      string
	Message     string
	// Partial は、ランタイムが 16KiB ごとに分けた行の、続きがある方(最後の行ではない)かを表す
	Partial   bool
	truncated bool
}

// Truncated は、長すぎて切った行かを返す(メトリクスに数える)。
func (entry Entry) Truncated() bool {
	return entry.truncated
}

// EntryPolicy は、受け取った1件を Entry にする決まり(行の長さと保存期間)。
type EntryPolicy struct {
	maxLineBytes int
	retention    Retention
}

// NewEntryPolicy は決まりを作る。行の上限が 1 バイト未満では、何も保存できないので断る。
func NewEntryPolicy(maxLineBytes int, retention Retention) (EntryPolicy, error) {
	if maxLineBytes < 1 {
		return EntryPolicy{}, errors.New("行の長さの上限は 1 バイト以上にしてください")
	}
	return EntryPolicy{maxLineBytes: maxLineBytes, retention: retention}, nil
}

// Build は、受け取った1件を検証して Entry にする。now は受け取った時刻。
// 捨てるときは、理由のエラー(ErrInvalidLabels など)を返す。
func (policy EntryPolicy) Build(raw RawEntry, now time.Time) (Entry, error) {
	// 利用者のコンテナのログに、実行基盤のラベルが付くことはない(Pod のラベルは実行基盤が付ける)ので、
	// 印とラベルがそろったものだけを受け取り、他の Pod のログを混ぜない
	if raw.ManagedBy != sharedmodel.ManagedByValue {
		return Entry{}, ErrInvalidLabels
	}
	tenantID, tenantOK := normalizeUUID(raw.TenantID)
	workloadID, workloadOK := normalizeUUID(raw.WorkloadID)
	specVersion, versionErr := strconv.Atoi(raw.SpecVersion)
	if !tenantOK || !workloadOK || versionErr != nil || specVersion < 1 || specVersion > math.MaxInt32 {
		return Entry{}, ErrInvalidLabels
	}
	instance := sanitize(raw.Instance)
	if instance == "" || len(instance) > maxInstanceBytes {
		return Entry{}, ErrInvalidLabels
	}
	if raw.Stream != "stdout" && raw.Stream != "stderr" {
		return Entry{}, ErrInvalidStream
	}
	moment, err := policy.resolveTime(raw.Time, now)
	if err != nil {
		return Entry{}, err
	}
	message, truncated := policy.fitMessage(sanitize(raw.Message))
	return Entry{
		Time: moment, TenantID: tenantID, WorkloadID: workloadID, Instance: instance,
		SpecVersion: specVersion, Stream: raw.Stream, Message: message, Partial: raw.Partial == "true", truncated: truncated,
	}, nil
}

// resolveTime は、行の時刻を決める。読めない時刻と、受け取った時刻より 1 日以上先の時刻は、受け取った時刻にする
// (時計の狂いで、ずっと先のパーティションを作らせないため)。保存期間より古いものは捨てる。
// PostgreSQL の timestamptz はマイクロ秒までなので、それより細かい桁は切る。
func (policy EntryPolicy) resolveTime(value string, now time.Time) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.After(now.Add(maxFutureSkew)) {
		parsed = now
	}
	if parsed.Before(policy.retention.Cutoff(now)) {
		return time.Time{}, ErrTooOld
	}
	return parsed.UTC().Truncate(time.Microsecond), nil
}

// fitMessage は、行が上限を超えていれば、文字の途中で切らずに切って、印を付ける。
func (policy EntryPolicy) fitMessage(message string) (fitted string, truncated bool) {
	if len(message) <= policy.maxLineBytes {
		return message, false
	}
	cut := policy.maxLineBytes
	// UTF-8 の文字の先頭まで戻す(文字の途中で切ると、壊れた文字が保存される)
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut] + truncationMarker, true
}

// sanitize は、PostgreSQL の text に入らない値を取り除く。
// NUL は入らないので取り除き、壊れた UTF-8 は置き換え文字にする(どちらも、書き込み全体の失敗を避けるため)。
func sanitize(value string) string {
	value = strings.ReplaceAll(value, "\x00", "")
	return strings.ToValidUTF8(value, "�")
}

// normalizeUUID は、UUID の形(8-4-4-4-12 の 16 進数)なら、小文字にして返す。
func normalizeUUID(value string) (string, bool) {
	if len(value) != 36 {
		return "", false
	}
	for index := 0; index < len(value); index++ {
		character := value[index]
		switch index {
		case 8, 13, 18, 23:
			if character != '-' {
				return "", false
			}
		default:
			isHex := (character >= '0' && character <= '9') || (character >= 'a' && character <= 'f') || (character >= 'A' && character <= 'F')
			if !isHex {
				return "", false
			}
		}
	}
	return strings.ToLower(value), true
}

// IngestResult は、受け取った1つの本文の結果。
type IngestResult struct {
	Accepted int `json:"accepted"` // 保存した行の数
	Dropped  int `json:"dropped"`  // 捨てた行の数
}
