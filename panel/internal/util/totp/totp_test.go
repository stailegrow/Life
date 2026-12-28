package totp

import (
	"testing"
	"time"

	"github.com/xlzd/gotp"
)

func TestVerifyWithSkew(t *testing.T) {
	secret := "JBSWY3DPEHPK3PXP"
	totp := gotp.NewDefaultTOTP(secret)
	// Anchor mid-window so a step boundary can't fall between sampling and verify.
	now := time.Unix((time.Now().Unix()/30)*30+15, 0).UTC()

	if !VerifyWithSkew(secret, totp.AtTime(now), now) {
		t.Fatal("current window code should verify")
	}
	if !VerifyWithSkew(secret, totp.AtTime(now.Add(-30*time.Second)), now) {
		t.Fatal("previous window code should verify (clock skew)")
	}
	if !VerifyWithSkew(secret, totp.AtTime(now.Add(30*time.Second)), now) {
		t.Fatal("next window code should verify (clock skew)")
	}
	if VerifyWithSkew(secret, totp.AtTime(now.Add(-60*time.Second)), now) {
		t.Fatal("code two windows old should not verify")
	}
	if VerifyWithSkew(secret, totp.AtTime(now.Add(60*time.Second)), now) {
		t.Fatal("code two windows ahead should not verify")
	}
	if VerifyWithSkew(secret, "000000", now) {
		t.Fatal("wrong code should not verify")
	}
}

func TestVerifyWithSkewRejectsEmptySecret(t *testing.T) {
	now := time.Now()
	code := gotp.NewDefaultTOTP("").AtTime(now)
	if VerifyWithSkew("", code, now) {
		t.Fatal("empty 2FA secret authenticated with predictable code")
	}
}

func TestVerifyWithSkewNormalizesOrRejectsMalformedSecret(t *testing.T) {
	now := time.Now()
	code := gotp.NewDefaultTOTP("JBSWY3DPEHPK3PXP").AtTime(now)
	if !VerifyWithSkew("jbsw y3dp ehpk3pxp", code, now) {
		t.Fatal("lowercase spaced secret should verify")
	}
	if VerifyWithSkew("not base32!", code, now) {
		t.Fatal("malformed secret should fail closed")
	}
}
