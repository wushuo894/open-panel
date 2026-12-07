package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

type Token struct {
	Value     string
	ID        string
	SessionID string
	ExpiresAt int64
}

type Claims struct {
	Username     string
	ID           string
	SessionID    string
	LoginIP      string
	TokenVersion int
	ExpiresAt    int64
}

type JWTService struct{}

func NewJWTService() *JWTService {
	return &JWTService{}
}

func (j *JWTService) Create(security *model.Security, ip string) Token {
	issuedAt := time.Now().Unix()
	var expiresAt int64
	if security.TokenValidHours != 0 {
		hours := security.TokenValidHours
		if hours < 1 {
			hours = 1
		}
		expiresAt = issuedAt + int64(hours)*3600
	}
	id := config.NewUUID()
	sessionID := config.NewUUID()

	payload := map[string]any{
		"iss": "open-panel",
		"sub": security.Username,
		"iat": issuedAt,
		"jti": id,
		"sid": sessionID,
		"ver": security.TokenVersion,
		"ip":  ip,
	}
	if expiresAt > 0 {
		payload["exp"] = expiresAt
	}

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	bodyBytes, _ := json.Marshal(payload)
	body := base64.RawURLEncoding.EncodeToString(bodyBytes)
	unsigned := header + "." + body
	sig := j.sign(unsigned, security.JwtSecret)
	return Token{
		Value:     unsigned + "." + sig,
		ID:        id,
		SessionID: sessionID,
		ExpiresAt: expiresAt,
	}
}

func (j *JWTService) Verify(token string, security *model.Security, currentIP string) *Claims {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	unsigned := parts[0] + "." + parts[1]
	actual, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil
	}
	expected, err := base64.RawURLEncoding.DecodeString(j.sign(unsigned, security.JwtSecret))
	if err != nil || !hmac.Equal(actual, expected) {
		return nil
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return nil
	}
	claims := &Claims{
		Username:     asString(payload["sub"]),
		ID:           asString(payload["jti"]),
		SessionID:    asString(payload["sid"]),
		LoginIP:      asString(payload["ip"]),
		TokenVersion: int(asInt64(payload["ver"])),
		ExpiresAt:    asInt64(payload["exp"]),
	}
	if claims.Username != security.Username {
		return nil
	}
	if claims.ExpiresAt > 0 && claims.ExpiresAt <= time.Now().Unix() {
		return nil
	}
	if claims.TokenVersion != security.TokenVersion {
		return nil
	}
	if security.ForbidMultipleLogin && claims.SessionID != security.ActiveSessionId {
		return nil
	}
	if security.InvalidateOnIpChange && claims.LoginIP != currentIP {
		return nil
	}
	idHash := j.SHA256(claims.ID)
	for _, item := range security.RevokedTokens {
		if item.IdHash == idHash {
			return nil
		}
	}
	return claims
}

func (j *JWTService) SHA256(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (j *JWTService) sign(value, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(value))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}
