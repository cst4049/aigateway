package security

import (
	"encoding/base64"
	"fmt"
	"strings"
)

const captchaAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

var captchaPalette = []string{"#0f172a", "#1e3a8a", "#7c2d12", "#14532d", "#581c87", "#9f1239"}

// GenerateCaptcha returns a four-character answer and an SVG data URI that
// renders it with per-character rotation and background noise. The answer is
// never stored in plaintext by the caller.
func GenerateCaptcha() (string, string, error) {
	var answer strings.Builder
	for i := 0; i < 4; i++ {
		index, err := randomIndex(len(captchaAlphabet))
		if err != nil {
			return "", "", err
		}
		answer.WriteByte(captchaAlphabet[index])
	}
	var svg strings.Builder
	svg.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="168" height="56" viewBox="0 0 168 56" role="img" aria-label="captcha">`)
	svg.WriteString(`<rect width="168" height="56" rx="10" fill="#f8fafc"/>`)
	for i := 0; i < 5; i++ {
		x1, _ := randomIndex(168)
		y1, _ := randomIndex(56)
		x2, _ := randomIndex(168)
		y2, _ := randomIndex(56)
		color := captchaPalette[i%len(captchaPalette)]
		svg.WriteString(fmt.Sprintf(`<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="1" opacity="0.25"/>`, x1, y1, x2, y2, color))
	}
	for i := 0; i < 9; i++ {
		cx, _ := randomIndex(168)
		cy, _ := randomIndex(56)
		r, _ := randomIndex(3)
		color := captchaPalette[(i+2)%len(captchaPalette)]
		svg.WriteString(fmt.Sprintf(`<circle cx="%d" cy="%d" r="%d" fill="%s" opacity="0.18"/>`, cx, cy, r+1, color))
	}
	for i, char := range answer.String() {
		x := 16 + i*36
		y, _ := randomIndex(9)
		rotation, _ := randomIndex(31)
		color := captchaPalette[i%len(captchaPalette)]
		svg.WriteString(fmt.Sprintf(
			`<text x="%d" y="%d" fill="%s" font-family="Verdana,DejaVu Sans,sans-serif" font-size="32" font-weight="700" transform="rotate(%d %d %d)">%c</text>`,
			x, 39+y-4, color, rotation-15, x+9, 30, char,
		))
	}
	svg.WriteString(`</svg>`)
	encoded := base64.StdEncoding.EncodeToString([]byte(svg.String()))
	return answer.String(), "data:image/svg+xml;base64," + encoded, nil
}

// NormalizeCaptchaAnswer trims whitespace and upper-cases the answer so the
// comparison is forgiving about how a person types it.
func NormalizeCaptchaAnswer(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}
