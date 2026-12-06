package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	paneljwt "panel/internal/pkg/jwt"

	"github.com/gin-gonic/gin"
)

type JWTClaims = paneljwt.Claims

// TokenVersionValidator checks whether a parsed JWT's tokenVersion is still active for username.
type TokenVersionValidator func(ctx context.Context, username string, tokenVersion int64) error

func GenerateToken(username, secret string, expireDuration time.Duration) (string, error) {
	return paneljwt.GenerateToken(username, secret, expireDuration)
}

func GenerateTokenWithVersion(username string, tokenVersion int64, secret string, expireDuration time.Duration) (string, error) {
	return paneljwt.GenerateTokenWithVersion(username, tokenVersion, secret, expireDuration)
}

func JWTAuth(secret string, validators ...TokenVersionValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authorization header required", "code": "UNAUTHORIZED"})
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token format", "code": "UNAUTHORIZED"})
			return
		}

		tokenString := parts[1]
		claims, err := paneljwt.ParseToken(tokenString, secret)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token is invalid or expired", "code": "UNAUTHORIZED"})
			return
		}

		for _, validate := range validators {
			if validate == nil {
				continue
			}
			if err := validate(c.Request.Context(), claims.Username, claims.TokenVersion); err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token has been revoked or is invalid", "code": "UNAUTHORIZED"})
				return
			}
		}

		c.Set("username", claims.Username)
		c.Next()
	}
}
