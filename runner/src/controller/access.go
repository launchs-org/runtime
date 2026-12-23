// Package controller は HTTP の入出力を担当する。手順は service に任せる。
package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// keyFollowDuration は、Workload の鍵での、1本の追尾の長さの上限。相手は Last-Event-ID でつなぎ直す。
// 鍵を確かめるのはつなぐときだけなので、使えなくした鍵で、いつまでもつながり続けないようにするため。
const keyFollowDuration = 5 * time.Minute

// Authorizer は、呼び出し元がその Workload に操作をしてよいかを確かめる(service.AuthService が満たす)。
type Authorizer interface {
	Authorize(ctx context.Context, principal model.Principal, action rule.Action, id sharedmodel.WorkloadID) error
}

// KeyLimiter は、Workload の鍵ごとに、呼び出し回数と追尾の数を制限する(service.KeyLimiter が満たす)。
type KeyLimiter interface {
	Allow(keyID string) (retryAfterSeconds int, allowed bool)
	StartFollow(keyID string) bool
	EndFollow(keyID string)
}

// Access は、認証と権限の確認に使う部品の一式。
type Access struct {
	Authenticator Authenticator
	Authorizer    Authorizer
	Limiter       KeyLimiter
}

// workloadKeyRoutes は、Workload の鍵で使える API だけの対応表を作る。
//
// PaaS の鍵の対応表とは分け、ここに登録したものと、機能が権限(Action)を書いたもののほかは、すべて 403 にする。
// API を足したときに権限の確認を書き忘れても、Workload の鍵には開かないようにするため。
func (access Access) workloadKeyRoutes(controllers Controllers) http.Handler {
	workloads, logs := controllers.Workloads, controllers.Logs
	mux := http.NewServeMux()
	// 一覧の対象は、handler が、読める name だけに絞る
	mux.HandleFunc("GET /api/v1/tenants/{tenant_id}/workloads", workloads.list)
	for _, route := range []struct {
		pattern string
		action  rule.Action
		handler http.HandlerFunc
	}{
		{"GET /api/v1/workloads/{workload_id}", rule.ActionRead, workloads.get},
		{"GET /api/v1/workloads/{workload_id}/specs", rule.ActionRead, workloads.listSpecs},
		{"GET /api/v1/workloads/{workload_id}/specs/{version}", rule.ActionRead, workloads.getSpec},
		{"GET /api/v1/workloads/{workload_id}/instances", rule.ActionRead, controllers.Instances.list},
		{"PATCH /api/v1/workloads/{workload_id}", rule.ActionScale, workloads.scale},
		{"POST /api/v1/workloads/{workload_id}/restart", rule.ActionRestart, workloads.restart},
		{"GET /api/v1/workloads/{workload_id}/logs", rule.ActionLogs, access.limitFollow(logs.listByWorkload)},
	} {
		mux.HandleFunc(route.pattern, access.require(route.action, route.handler))
	}
	// 機能ごとのパッケージの API は、権限(Action)を書いたものだけを開く
	for _, feature := range controllers.Features {
		for _, route := range feature.Routes() {
			if route.Action != "" {
				mux.HandleFunc(route.Pattern, access.require(route.Action, route.Handler))
			}
		}
	}
	mux.HandleFunc("/", forbidden)
	return mux
}

// require は、パスの Workload に action をしてよいかを確かめてから、next を呼ぶ。
func (access Access) require(action rule.Action, next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		id, ok := web.WorkloadIDFrom(writer, request)
		if !ok {
			return
		}
		if err := access.Authorizer.Authorize(request.Context(), principalFrom(request.Context()), action, id); err != nil {
			writeWorkloadError(request.Context(), writer, err)
			return
		}
		next(writer, request)
	}
}

// limitFollow は、ログの追尾なら、鍵ごとの同時の数と、1本の長さを制限する。
func (access Access) limitFollow(next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Query().Get("follow") != "true" {
			next(writer, request)
			return
		}
		keyID := principalFrom(request.Context()).KeyID()
		if !access.Limiter.StartFollow(keyID) {
			writer.Header().Set("Retry-After", followRetryAfter)
			web.WriteError(writer, http.StatusTooManyRequests, web.CodeRateLimited, "この鍵での同時のログの追尾が多すぎます")
			return
		}
		defer access.Limiter.EndFollow(keyID)
		ctx, cancel := context.WithTimeout(request.Context(), keyFollowDuration)
		defer cancel()
		next(writer, request.WithContext(ctx))
	}
}

// requireAuth は Authorization: Bearer <鍵> を確かめ、呼び出し元を context に入れて、鍵の種類ごとの対応表に渡す。
// 鍵が無いか正しくなければ 401、Workload の鍵で呼びすぎなら 429 を返す。
// 回数は、認証を通った後に数える。通らない鍵で、正しい鍵の枠を使い切ったり、数える表を膨らませたりできないようにするため。
func (access Access) requireAuth(paas, workloadKey http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		principal, ok := access.authenticate(writer, request)
		if !ok {
			return
		}
		authorized := request.WithContext(context.WithValue(request.Context(), principalContextKey{}, principal))
		if principal.IsPaaS() {
			paas.ServeHTTP(writer, authorized)
			return
		}
		if seconds, allowed := access.Limiter.Allow(principal.KeyID()); !allowed {
			writer.Header().Set("Retry-After", strconv.Itoa(seconds))
			web.WriteError(writer, http.StatusTooManyRequests, web.CodeRateLimited, "呼び出し回数の上限を超えました。Retry-After の秒数を待ってください")
			return
		}
		workloadKey.ServeHTTP(writer, authorized)
	})
}

// authenticate は、鍵を確かめる。通らなければ応答を書いて false を返す。
func (access Access) authenticate(writer http.ResponseWriter, request *http.Request) (model.Principal, bool) {
	token, found := bearerToken(request)
	if !found {
		unauthorized(writer)
		return model.Principal{}, false
	}
	principal, err := access.Authenticator.Authenticate(request.Context(), token)
	switch {
	case err == nil:
		return principal, true
	case errors.Is(err, model.ErrUnauthorized):
		unauthorized(writer)
	default:
		// DB を読めないのを 401 にすると、正しい鍵を捨てさせてしまう
		web.WriteCommonError(request.Context(), writer, err)
	}
	return model.Principal{}, false
}

// forbidden は、Workload の鍵では使えない API に 403 を返す。
func forbidden(writer http.ResponseWriter, _ *http.Request) {
	web.WriteError(writer, http.StatusForbidden, web.CodeForbidden, "この操作の権限がありません")
}
