package auth

import (
	"testing"
	"time"
)

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("SuperSecret4K!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	ok, err := VerifyPassword("SuperSecret4K!", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword should succeed for matching password: ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword("WrongPassword", hash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword should fail for wrong password: ok=%v err=%v", ok, err)
	}
}

func TestJWTIssueVerifyAndExpiry(t *testing.T) {
	baseTime := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	svc := NewService("unit-test-secret-key")
	svc.now = func() time.Time { return baseTime }

	pair, err := svc.IssueTokens("user-1", "timo", "admin")
	if err != nil {
		t.Fatalf("IssueTokens failed: %v", err)
	}

	claims, err := svc.VerifyToken(pair.AccessToken, "access")
	if err != nil {
		t.Fatalf("VerifyToken access failed: %v", err)
	}
	if claims.UserID != "user-1" || claims.Role != "admin" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Reject refresh token when access token is expected
	if _, err := svc.VerifyToken(pair.RefreshToken, "access"); err == nil {
		t.Fatalf("expected refresh token to be rejected as access token")
	}

	// Advance clock past AccessTokenTTL -> must be rejected (401)
	svc.now = func() time.Time { return baseTime.Add(AccessTokenTTL + time.Minute) }
	if _, err := svc.VerifyToken(pair.AccessToken, "access"); err == nil {
		t.Fatalf("expected expired access token to fail verification")
	}

	// Refresh token should still be valid before RefreshTokenTTL
	if _, err := svc.VerifyToken(pair.RefreshToken, "refresh"); err != nil {
		t.Fatalf("expected refresh token to remain valid: %v", err)
	}
}
