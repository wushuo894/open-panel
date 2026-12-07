package auth

import (
	"net"
	"net/http"
	"strings"

	"github.com/wushuo894/open-panel/internal/config"
)

type ClientIPResolver struct {
	repo *config.Repository
}

func NewClientIPResolver(repo *config.Repository) *ClientIPResolver {
	return &ClientIPResolver{repo: repo}
}

func (r *ClientIPResolver) Resolve(req *http.Request) string {
	remote := stripPort(req.RemoteAddr)
	if !r.MatchesAny(remote, r.repo.Get().Security.TrustedProxyIps) {
		return remote
	}
	forwarded := req.Header.Get("X-Forwarded-For")
	if strings.TrimSpace(forwarded) == "" {
		return remote
	}
	parts := strings.Split(forwarded, ",")
	return strings.TrimSpace(parts[0])
}

func (r *ClientIPResolver) IsPrivate(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	return ip.IsUnspecified() ||
		ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsPrivate()
}

func (r *ClientIPResolver) MatchesAny(ipStr string, rules []string) bool {
	if len(rules) == 0 {
		return false
	}
	for _, rule := range rules {
		trimmed := strings.TrimSpace(rule)
		if trimmed == "" {
			continue
		}
		if matchesRule(ipStr, trimmed) {
			return true
		}
	}
	return false
}

func matchesRule(ipStr, rule string) bool {
	if !strings.Contains(rule, "/") {
		return strings.EqualFold(strings.TrimSpace(ipStr), rule)
	}
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	_, network, err := net.ParseCIDR(rule)
	if err != nil {
		return false
	}
	return network.Contains(ip)
}

func stripPort(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return host
	}
	return strings.Trim(remoteAddr, "[]")
}
