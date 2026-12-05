// Package charmap provides a dependency-free GBK (CP936) decoder plus small
// encoding-detection helpers used when sniffing CSV files before import.
//
// The decode table is generated from the glibc GBK charmap by
// cmd/gencharmap, so the running service needs nothing outside the Go
// standard library.
package charmap

import (
	"errors"
	"unicode/utf8"
)

// ErrInvalidGBK is returned by Decode when the input contains a byte sequence
// that has no GBK mapping.
var ErrInvalidGBK = errors.New("invalid GBK byte sequence")

// DecodeGBK converts a GBK encoded byte slice into UTF-8 bytes. Undefined
// byte pairs are replaced with the Unicode replacement character, mirroring
// the behaviour of encoding/charmap decoders in lossy mode.
func DecodeGBK(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		lead := b[i]
		if lead < 0x80 {
			out = append(out, lead)
			i++
			continue
		}
		if i+1 >= len(b) {
			out = appendReplacement(out)
			i++
			continue
		}
		trail := b[i+1]
		if r, ok := lookupGBK(lead, trail); ok {
			var buf [4]byte
			n := utf8.EncodeRune(buf[:], r)
			out = append(out, buf[:n]...)
		} else {
			out = appendReplacement(out)
		}
		i += 2
	}
	return out
}

// CountGBKInvalid reports how many bytes belong to malformed GBK sequences.
// A lead byte with no valid trailing byte (or missing trail at EOF) counts as
// one invalid byte; an undefined pair counts as two.
func CountGBKInvalid(b []byte) int {
	invalid := 0
	for i := 0; i < len(b); {
		lead := b[i]
		if lead < 0x80 {
			i++
			continue
		}
		if i+1 >= len(b) {
			invalid++
			i++
			continue
		}
		if _, ok := lookupGBK(lead, b[i+1]); ok {
			i += 2
		} else {
			invalid += 2
			i += 2
		}
	}
	return invalid
}

func lookupGBK(lead, trail byte) (rune, bool) {
	if trails, ok := gbkDouble[lead]; ok {
		if r, ok := trails[trail]; ok {
			return r, true
		}
	}
	if r := gbkSingle[lead]; r != 0 {
		return r, true
	}
	return 0, false
}

func appendReplacement(out []byte) []byte {
	return append(out, '\xef', '\xbf', '\xbd')
}
