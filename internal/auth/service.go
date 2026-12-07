package auth

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

const bcryptCost = 12

type attemptsRecord struct {
	count       int
	lockedUntil int64
}

type Service struct {
	repo       *config.Repository
	jwtService *JWTService
	mu         sync.Mutex
	attempts   map[string]attemptsRecord
}

func NewService(repo *config.Repository, jwtService *JWTService) *Service {
	return &Service{
		repo:       repo,
		jwtService: jwtService,
		attempts:   make(map[string]attemptsRecord),
	}
}

func (s *Service) Setup(username, password, ip string) (*model.LoginResult, error) {
	if err := validateCredentials(username, password); err != nil {
		return nil, err
	}
	if s.repo.Get().Security.Initialized {
		return nil, model.Conflict("管理员账号已经初始化")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return nil, fmt.Errorf("密码加密失败: %w", err)
	}
	_, err = s.repo.Update(func(cfg *model.PanelConfig) {
		cfg.Security.Username = strings.TrimSpace(username)
		cfg.Security.PasswordHash = string(hash)
		cfg.Security.Initialized = true
	})
	if err != nil {
		return nil, err
	}
	return s.Login(strings.TrimSpace(username), password, ip)
}

func (s *Service) Login(username, password, ip string) (*model.LoginResult, error) {
	security := s.repo.Get().Security
	if !security.Initialized {
		return nil, model.Conflict("请先初始化管理员账号")
	}
	now := time.Now().UnixMilli()
	s.mu.Lock()
	current, exists := s.attempts[ip]
	s.mu.Unlock()
	if security.LimitLoginAttempts && exists && current.lockedUntil > now {
		minutes := (current.lockedUntil - now + 59_999) / 60_000
		if minutes < 1 {
			minutes = 1
		}
		return nil, model.Conflictf("登录尝试过多，请在 %d 分钟后重试", minutes)
	}
	if security.Username != username || bcrypt.CompareHashAndPassword([]byte(security.PasswordHash), []byte(password)) != nil {
		s.registerFailure(ip, security, now)
		return nil, model.BadRequest("用户名或密码错误")
	}
	s.mu.Lock()
	delete(s.attempts, ip)
	s.mu.Unlock()

	token := s.jwtService.Create(security, ip)
	if security.ForbidMultipleLogin {
		if _, err := s.repo.Update(func(cfg *model.PanelConfig) {
			cfg.Security.ActiveSessionId = token.SessionID
		}); err != nil {
			return nil, err
		}
	}
	return &model.LoginResult{
		Token:     token.Value,
		ExpiresAt: token.ExpiresAt,
		Username:  security.Username,
	}, nil
}

func (s *Service) Authenticate(token, ip string) *Claims {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	return s.jwtService.Verify(token, s.repo.Get().Security, ip)
}

func (s *Service) Logout(claims *Claims) error {
	if claims == nil {
		return nil
	}
	_, err := s.repo.Update(func(cfg *model.PanelConfig) {
		now := time.Now().Unix()
		kept := make([]model.RevokedToken, 0, len(cfg.Security.RevokedTokens)+1)
		for _, item := range cfg.Security.RevokedTokens {
			if item.ExpiresAt == 0 || item.ExpiresAt > now {
				kept = append(kept, item)
			}
		}
		kept = append(kept, model.RevokedToken{
			IdHash:    s.jwtService.SHA256(claims.ID),
			ExpiresAt: claims.ExpiresAt,
		})
		cfg.Security.RevokedTokens = kept
	})
	return err
}

func (s *Service) ChangePassword(currentPassword, newPassword string) error {
	security := s.repo.Get().Security
	if bcrypt.CompareHashAndPassword([]byte(security.PasswordHash), []byte(currentPassword)) != nil {
		return model.BadRequest("当前密码不正确")
	}
	if err := validateCredentials(security.Username, newPassword); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcryptCost)
	if err != nil {
		return fmt.Errorf("密码加密失败: %w", err)
	}
	_, err = s.repo.Update(func(cfg *model.PanelConfig) {
		cfg.Security.PasswordHash = string(hash)
		cfg.Security.TokenVersion++
		cfg.Security.ActiveSessionId = ""
		cfg.Security.RevokedTokens = []model.RevokedToken{}
	})
	return err
}

func (s *Service) ChangeUsername(currentPassword, newUsername string) error {
	security := s.repo.Get().Security
	if bcrypt.CompareHashAndPassword([]byte(security.PasswordHash), []byte(currentPassword)) != nil {
		return model.BadRequest("当前密码不正确")
	}
	if err := validateUsername(newUsername); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(newUsername)
	if security.Username == trimmed {
		return model.BadRequest("新用户名不能与当前用户名相同")
	}
	_, err := s.repo.Update(func(cfg *model.PanelConfig) {
		cfg.Security.Username = trimmed
		cfg.Security.TokenVersion++
		cfg.Security.ActiveSessionId = ""
		cfg.Security.RevokedTokens = []model.RevokedToken{}
	})
	return err
}

func (s *Service) registerFailure(ip string, security *model.Security, now int64) {
	if !security.LimitLoginAttempts {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.attempts[ip]
	count := 1
	if ok && prev.lockedUntil == 0 {
		count = prev.count + 1
	}
	maxAttempts := security.MaxLoginAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	lockMinutes := security.LoginLockMinutes
	if lockMinutes < 1 {
		lockMinutes = 1
	}
	var lockedUntil int64
	if count >= maxAttempts {
		lockedUntil = now + int64(lockMinutes)*60_000
	}
	s.attempts[ip] = attemptsRecord{count: count, lockedUntil: lockedUntil}
}

func validateCredentials(username, password string) error {
	if err := validateUsername(username); err != nil {
		return err
	}
	if len(password) < 8 || len(password) > 128 {
		return model.BadRequest("密码长度应为 8 到 128 个字符")
	}
	return nil
}

func validateUsername(username string) error {
	trimmed := strings.TrimSpace(username)
	if len(trimmed) < 3 || len(trimmed) > 64 {
		return model.BadRequest("用户名长度应为 3 到 64 个字符")
	}
	return nil
}
