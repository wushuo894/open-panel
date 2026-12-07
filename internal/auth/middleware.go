package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

type contextKey string

const claimsContextKey contextKey = "openPanelClaims"

func ClaimsFromContext(ctx context.Context) *Claims {
	if c, ok := ctx.Value(claimsContextKey).(*Claims); ok {
		return c
	}
	return nil
}

type Middleware struct {
	repo       *config.Repository
	ipResolver *ClientIPResolver
	authSvc    *Service
}

func NewMiddleware(repo *config.Repository, ipResolver *ClientIPResolver, authSvc *Service) *Middleware {
	return &Middleware{
		repo:       repo,
		ipResolver: ipResolver,
		authSvc:    authSvc,
	}
}

func (m *Middleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		w.Header().Set("X-Open-Panel", "true")

		security := m.repo.Get().Security
		path := r.URL.Path
		ip := m.ipResolver.Resolve(r)

		applyCORS(r, w, security, path)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if security.ForbidPublicAccess && !m.ipResolver.IsPrivate(ip) && path != "/api/public/health" {
			writeAuthError(w, http.StatusForbidden, "已禁止公网访问")
			return
		}
		authArea := strings.HasPrefix(path, "/api/admin/") ||
			(strings.HasPrefix(path, "/api/auth/") && !strings.HasSuffix(path, "/status"))
		if authArea && len(security.IpAllowlist) > 0 && !m.ipResolver.MatchesAny(ip, security.IpAllowlist) {
			writeAuthError(w, http.StatusForbidden, "当前 IP 不在管理白名单中")
			return
		}

		token := ""
		if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
			token = strings.TrimPrefix(authHeader, "Bearer ")
		}
		claims := m.authSvc.Authenticate(token, ip)
		if claims != nil {
			r = r.WithContext(context.WithValue(r.Context(), claimsContextKey, claims))
		}

		publicNeedsLogin := strings.HasPrefix(path, "/api/public/") &&
			path != "/api/public/health" &&
			!security.AnonymousAccess
		adminNeedsLogin := strings.HasPrefix(path, "/api/admin/")
		if (publicNeedsLogin || adminNeedsLogin) && claims == nil {
			writeAuthError(w, http.StatusUnauthorized, "请先登录")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func applyCORS(r *http.Request, w http.ResponseWriter, security *model.Security, path string) {
	if !security.AllowCors || !strings.HasPrefix(path, "/api/public/") {
		return
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return
	}
	if slices.Contains(security.CorsOrigins, "*") || slices.Contains(security.CorsOrigins, origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	}
}

func writeAuthError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(model.Error(status, message))
}
