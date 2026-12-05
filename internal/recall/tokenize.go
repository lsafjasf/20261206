package recall

import "strings"

// isCJK reports whether r is a CJK ideograph (or kana) that does not need
// whitespace word boundaries.
func isCJK(r rune) bool {
	switch {
	case r >= 0x3040 && r <= 0x30FF:
		return true
	case r >= 0x3400 && r <= 0x4DBF:
		return true
	case r >= 0x4E00 && r <= 0x9FFF:
		return true
	case r >= 0xF900 && r <= 0xFAFF:
		return true
	}
	return false
}

// Tokens splits text into lowercase latin words and individual CJK runes.
func Tokens(text string) []string {
	var tokens []string
	var latin strings.Builder
	flush := func() {
		if latin.Len() > 0 {
			tokens = append(tokens, latin.String())
			latin.Reset()
		}
	}
	for _, r := range text {
		switch {
		case isCJK(r):
			flush()
			tokens = append(tokens, string(r))
		case r == '_' || (r >= '0' && r <= '9') ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			for _, lr := range strings.ToLower(string(r)) {
				latin.WriteRune(lr)
			}
		default:
			flush()
		}
	}
	flush()
	return tokens
}

// ContainsSurface reports whether text contains the surface form. CJK
// surfaces match as substrings; latin surfaces match whole lowercase tokens.
func ContainsSurface(text, surface string) bool {
	s := strings.TrimSpace(surface)
	if s == "" {
		return false
	}
	if hasCJK(s) {
		return strings.Contains(strings.ToLower(text), strings.ToLower(s))
	}
	want := strings.ToLower(s)
	for _, t := range Tokens(text) {
		if t == want {
			return true
		}
	}
	return false
}

func hasCJK(s string) bool {
	for _, r := range s {
		if isCJK(r) {
			return true
		}
	}
	return false
}
