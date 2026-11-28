package jwt_test

import (
	"testing"
	"time"

	"panel/internal/pkg/jwt"
)

func TestJWT_GenerateAndParse(t *testing.T) {
	secret := "my-secret-key"
	username := "admin"

	token, err := jwt.GenerateToken(username, secret, 1*time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	claims, err := jwt.ParseToken(token, secret)
	if err != nil {
		t.Fatalf("ParseToken failed: %v", err)
	}

	if claims.Username != username {
		t.Errorf("expected username %s, got %s", username, claims.Username)
	}

	// Test invalid secret
	_, err = jwt.ParseToken(token, "wrong-secret")
	if err == nil {
		t.Errorf("expected error with wrong secret, got nil")
	}

	// Test expired token
	expiredToken, err := jwt.GenerateToken(username, secret, -1*time.Minute)
	if err != nil {
		t.Fatalf("GenerateToken expired failed: %v", err)
	}
	_, err = jwt.ParseToken(expiredToken, secret)
	if err == nil {
		t.Errorf("expected error with expired token, got nil")
	}
}

func TestJWT_GenerateTokenWithVersion(t *testing.T) {
	secret := "my-secret-key"
	username := "admin"

	legacyToken, err := jwt.GenerateToken(username, secret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	legacyClaims, err := jwt.ParseToken(legacyToken, secret)
	if err != nil {
		t.Fatalf("ParseToken legacy failed: %v", err)
	}
	if legacyClaims.TokenVersion != 0 {
		t.Fatalf("expected default TokenVersion 0, got %d", legacyClaims.TokenVersion)
	}

	v3Token, err := jwt.GenerateTokenWithVersion(username, 3, secret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateTokenWithVersion failed: %v", err)
	}
	v3Claims, err := jwt.ParseToken(v3Token, secret)
	if err != nil {
		t.Fatalf("ParseToken v3 failed: %v", err)
	}
	if v3Claims.Username != username || v3Claims.TokenVersion != 3 {
		t.Fatalf("expected username=%s version=3, got %+v", username, v3Claims)
	}
}
