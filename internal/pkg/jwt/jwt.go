package jwt

import (
	"fmt"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	Username     string `json:"username"`
	TokenVersion int64  `json:"tokenVersion,omitempty"`
	jwtlib.RegisteredClaims
}

// GenerateToken generates a signed JWT with default TokenVersion 0.
func GenerateToken(username, secret string, expireDuration time.Duration) (string, error) {
	return GenerateTokenWithVersion(username, 0, secret, expireDuration)
}

// GenerateTokenWithVersion generates a signed JWT carrying the caller's tokenVersion claim.
func GenerateTokenWithVersion(username string, tokenVersion int64, secret string, expireDuration time.Duration) (string, error) {
	now := time.Now()
	claims := Claims{
		Username:     username,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwtlib.RegisteredClaims{
			ExpiresAt: jwtlib.NewNumericDate(now.Add(expireDuration)),
			IssuedAt:  jwtlib.NewNumericDate(now),
			Subject:   username,
		},
	}
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

func ParseToken(tokenString, secret string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwtlib.ParseWithClaims(tokenString, claims, func(t *jwtlib.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwtlib.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(secret), nil
	})
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("token is invalid or expired: %w", err)
	}
	return claims, nil
}
