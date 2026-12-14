package model

import (
	"fmt"
	"strings"
)

// Department codes are built like an address: every level is one 2-character
// Base36 segment, so the prefix of a code always identifies its ancestors.
// "42" is a top-level department, "4210" its child and "421024" a grandchild.
// The "00" segment is reserved, which leaves 1295 departments per parent.
const (
	UnitCodeSegmentLen = 2
	UnitCodeMaxDepth   = 8
	UnitCodeMaxLen     = UnitCodeSegmentLen * UnitCodeMaxDepth
	UnitCodeMaxSeq     = 36*36 - 1
)

const unitCodeAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// FormatUnitCodeSegment turns a per-parent sequence number into its Base36
// segment. Sequences start at one; zero is reserved so an empty code stays
// distinguishable from a real department.
func FormatUnitCodeSegment(seq int) (string, error) {
	if seq < 1 || seq > UnitCodeMaxSeq {
		return "", fmt.Errorf("department code sequence %d is out of range", seq)
	}
	return string([]byte{unitCodeAlphabet[seq/36], unitCodeAlphabet[seq%36]}), nil
}

// DecodeUnitCodeSegment turns one 2-character Base36 segment back into its
// sequence number. It returns zero for malformed segments.
func DecodeUnitCodeSegment(segment string) int {
	if len(segment) != UnitCodeSegmentLen {
		return 0
	}
	value := 0
	for i := 0; i < len(segment); i++ {
		index := strings.IndexByte(unitCodeAlphabet, segment[i])
		if index < 0 {
			return 0
		}
		value = value*36 + index
	}
	return value
}

// ValidUnitCode reports whether a code has the shape of a department code:
// 2 to 16 uppercase Base36 characters in 2-character segments, with no "00".
func ValidUnitCode(code string) bool {
	if len(code) < UnitCodeSegmentLen || len(code) > UnitCodeMaxLen || len(code)%UnitCodeSegmentLen != 0 {
		return false
	}
	if code != strings.ToUpper(code) {
		return false
	}
	for i := 0; i < len(code); i += UnitCodeSegmentLen {
		segment := code[i : i+UnitCodeSegmentLen]
		if segment == "00" {
			return false
		}
		for j := 0; j < len(segment); j++ {
			if !strings.ContainsRune(unitCodeAlphabet, rune(segment[j])) {
				return false
			}
		}
	}
	return true
}

// UnitCodeParent returns the ancestor code, or an empty string for a
// top-level department.
func UnitCodeParent(code string) string {
	if len(code) <= UnitCodeSegmentLen {
		return ""
	}
	return code[:len(code)-UnitCodeSegmentLen]
}

// UnitCodeDepth returns the zero-based nesting level of a code.
func UnitCodeDepth(code string) int {
	return len(code)/UnitCodeSegmentLen - 1
}

// UnitCodeSubtreePattern returns the LIKE prefix that matches a department and
// all of its descendants. Codes contain only Base36 characters, so no LIKE
// escaping is needed.
func UnitCodeSubtreePattern(code string) string {
	if code == "" {
		return ""
	}
	return code + "%"
}
