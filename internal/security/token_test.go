package security

import (
	"strings"
	"testing"
)

func TestDeriveCSRFIsDeterministicAndBound(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	first := DeriveCSRF(secret, "session-token")
	second := DeriveCSRF(secret, "session-token")
	if first != second {
		t.Fatal("same secret and token must derive the same value")
	}
	if first == DeriveCSRF(secret, "other-token") {
		t.Fatal("different session tokens must derive different values")
	}
	if first == DeriveCSRF([]byte("another-secret"), "session-token") {
		t.Fatal("different secrets must derive different values")
	}
	if len(first) < 40 {
		t.Fatalf("unexpectedly short CSRF token: %q", first)
	}
}

func TestNormalizeInviteCode(t *testing.T) {
	if got := NormalizeInviteCode("  org-pcywr-wmm54  "); got != "ORGPCYWRWMM54" {
		t.Fatalf("unexpected normalization: %q", got)
	}
	if got := NormalizeInviteCode("ORG 12_34"); got != "ORG1234" {
		t.Fatalf("separators must be removed: %q", got)
	}
}

func TestGenerateInviteCode(t *testing.T) {
	code, hash, prefix, err := GenerateInviteCode()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(code, "ORG-") {
		t.Fatalf("unexpected code format: %q", code)
	}
	if len(prefix) != 7 || !strings.HasPrefix(code, prefix[:3]) {
		t.Fatalf("unexpected prefix %q for code %q", prefix, code)
	}
	if hash != SHA256Hex(NormalizeInviteCode(code)) {
		t.Fatal("stored hash must match the normalized display code")
	}
	otherCode, _, _, err := GenerateInviteCode()
	if err != nil {
		t.Fatal(err)
	}
	if otherCode == code {
		t.Fatal("invite codes must be unique")
	}
}

func TestSHA256Hex(t *testing.T) {
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := SHA256Hex("abc"); got != want {
		t.Fatalf("SHA256Hex(abc) = %s, want %s", got, want)
	}
}

func TestRandomToken(t *testing.T) {
	first, err := RandomToken(32)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RandomToken(32)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || len(first) < 40 {
		t.Fatalf("unexpected tokens: %q %q", first, second)
	}
}
