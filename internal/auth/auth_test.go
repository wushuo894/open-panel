package auth

import (
	"testing"

	"github.com/wushuo894/open-panel/internal/config"
)

func TestAuthLifecycleAndLockout(t *testing.T) {
	repo, err := config.NewRepository(t.TempDir())
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	jwtSvc := NewJWTService()
	svc := NewService(repo, jwtSvc)

	res, err := svc.Setup("admin", "password123", "127.0.0.1")
	if err != nil {
		t.Fatalf("Setup failed: %v", err)
	}
	if res.Token == "" || res.Username != "admin" {
		t.Fatalf("unexpected setup result: %+v", res)
	}

	claims := svc.Authenticate(res.Token, "127.0.0.1")
	if claims == nil || claims.Username != "admin" {
		t.Fatalf("expected valid claims, got %+v", claims)
	}

	if err := svc.Logout(claims); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if svc.Authenticate(res.Token, "127.0.0.1") != nil {
		t.Fatalf("expected revoked token to fail auth")
	}

	// 测试密码修改导致旧 token 失效
	loginRes, err := svc.Login("admin", "password123", "127.0.0.1")
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if err := svc.ChangePassword("password123", "newpassword456"); err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	if svc.Authenticate(loginRes.Token, "127.0.0.1") != nil {
		t.Fatalf("expected old token invalidated after password change")
	}

	// 测试多次错误登录触发锁定
	for i := 0; i < 5; i++ {
		if _, err := svc.Login("admin", "wrongpass", "10.0.0.5"); err == nil {
			t.Fatalf("expected login failure")
		}
	}
	if _, err := svc.Login("admin", "newpassword456", "10.0.0.5"); err == nil {
		t.Fatalf("expected lockout after 5 failed attempts")
	}
}

func TestClientIPResolverCIDR(t *testing.T) {
	repo, err := config.NewRepository(t.TempDir())
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	resolver := NewClientIPResolver(repo)
	if !resolver.IsPrivate("192.168.1.10") || !resolver.IsPrivate("127.0.0.1") {
		t.Fatalf("expected private IPs to be recognized")
	}
	if resolver.IsPrivate("8.8.8.8") {
		t.Fatalf("expected public IP not to be private")
	}
	if !resolver.MatchesAny("10.20.30.40", []string{"10.20.0.0/16"}) {
		t.Fatalf("expected CIDR match")
	}
	if resolver.MatchesAny("10.21.30.40", []string{"10.20.0.0/16"}) {
		t.Fatalf("expected CIDR non-match")
	}
}
