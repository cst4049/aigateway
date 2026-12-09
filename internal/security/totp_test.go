package security

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTOTPCodeMatchesRFC6238Vectors(t *testing.T) {
	// RFC 6238 Appendix B uses the ASCII secret "12345678901234567890" and
	// SHA-1. The project issues six-digit codes, so the test keeps the last six
	// digits of each eight-digit vector.
	secret := base32NoPad.EncodeToString([]byte("12345678901234567890"))
	vectors := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	}
	for _, vector := range vectors {
		code, err := TOTPCode(secret, time.Unix(vector.unix, 0))
		require.NoError(t, err)
		assert.Equal(t, vector.want, code, "unix %d", vector.unix)
	}
}

func TestMatchTOTPWindowAndRejection(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	require.NoError(t, err)
	now := time.Unix(1_700_000_000, 0)
	code, err := TOTPCode(secret, now)
	require.NoError(t, err)

	step, ok := MatchTOTP(secret, code, now.Add(30*time.Second), 1)
	require.True(t, ok, "the previous step must be accepted inside the window")
	assert.Equal(t, now.Unix()/totpPeriodSecs, step)

	_, ok = MatchTOTP(secret, code, now.Add(90*time.Second), 1)
	assert.False(t, ok, "a code outside the window must be rejected")
	_, ok = MatchTOTP(secret, "000000", now, 1)
	assert.False(t, ok, "an unrelated code must be rejected")
	_, ok = MatchTOTP("not-base32", code, now, 1)
	assert.False(t, ok, "an invalid secret must not validate")
}

func TestRecoveryCodesAreSingleUseShapedAndHashable(t *testing.T) {
	codes, err := GenerateRecoveryCodes()
	require.NoError(t, err)
	require.Len(t, codes, RecoveryCodeCount)

	seen := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		normalized := NormalizeRecoveryCode(code)
		assert.Len(t, normalized, 16, "recovery code %q", code)
		_, duplicate := seen[normalized]
		assert.False(t, duplicate, "recovery codes must be unique")
		seen[normalized] = struct{}{}
		assert.NotEqual(t, code, SHA256Hex(normalized), "only the hash may be stored")
	}
}

func TestOTPAuthURLContainsProvisioningParameters(t *testing.T) {
	url := OTPAuthURL("Org Portal", "alice", "JBSWY3DPEHPK3PXP")
	assert.Contains(t, url, "otpauth://totp/")
	assert.Contains(t, url, "secret=JBSWY3DPEHPK3PXP")
	assert.Contains(t, url, "issuer=Org+Portal")
	assert.Contains(t, url, "digits=6")
}
