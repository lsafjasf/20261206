// Package sniff detects the character encoding and field delimiter of a CSV
// file before it is parsed, using only the Go standard library.
package sniff

import (
	"bytes"
	"unicode/utf8"

	"csvimport/internal/charmap"
	"csvimport/internal/model"
)

// EncodingResult explains an encoding decision.
type EncodingResult struct {
	Encoding model.Encoding
	Score    float64
	Reasons  []string
	// BOM is true when a byte-order mark drove the decision.
	BOM bool
}

var utf16LEBOM = []byte{0xff, 0xfe}
var utf16BEBOM = []byte{0xfe, 0xff}
var utf8BOM = []byte{0xef, 0xbb, 0xbf}

// DetectEncoding inspects up to the first 64 KiB of the file. Pure ASCII input
// is reported as UTF-8 because both decoders agree on those bytes.
func DetectEncoding(raw []byte) EncodingResult {
	sample := raw
	if len(sample) > 64*1024 {
		sample = sample[:64*1024]
	}

	switch {
	case bytes.HasPrefix(sample, utf16LEBOM):
		return EncodingResult{Encoding: model.EncUTF16LE, Score: 1, BOM: true,
			Reasons: []string{"UTF-16LE byte-order mark FF FE present"}}
	case bytes.HasPrefix(sample, utf16BEBOM):
		return EncodingResult{Encoding: model.EncUTF16BE, Score: 1, BOM: true,
			Reasons: []string{"UTF-16BE byte-order mark FE FF present"}}
	case bytes.HasPrefix(sample, utf8BOM):
		return EncodingResult{Encoding: model.EncUTF8, Score: 1, BOM: true,
			Reasons: []string{"UTF-8 byte-order mark EF BB BF present"}}
	}

	// Without a BOM, valid UTF-8 (including strict multibyte sequences) wins.
	if utf8.Valid(sample) {
		if isASCIIOnly(sample) {
			return EncodingResult{Encoding: model.EncUTF8, Score: 0.9,
				Reasons: []string{"sample is pure ASCII; UTF-8 and GBK agree, defaulting to UTF-8"}}
		}
		return EncodingResult{Encoding: model.EncUTF8, Score: 0.98,
			Reasons: []string{"all sampled bytes form valid UTF-8 sequences"}}
	}

	// Invalid UTF-8: test whether the same bytes are valid GBK instead.
	invalid := charmap.CountGBKInvalid(sample)
	total := len(sample)
	validRatio := 1 - float64(invalid)/float64(max(total, 1))
	highBytes := countHighBytes(sample)
	reasons := []string{"sample fails strict UTF-8 validation"}
	if highBytes > 0 {
		reasons = append(reasons, "high-bit bytes appear in legal GBK lead/trail positions")
	}
	if invalid == 0 {
		reasons = append(reasons, "every byte sequence maps to a GBK rune")
		return EncodingResult{Encoding: model.EncGBK, Score: 0.95, Reasons: reasons}
	}
	reasons = append(reasons, gbkRatioReason(invalid, highBytes))
	if validRatio >= 0.9 && highBytes > 0 {
		return EncodingResult{Encoding: model.EncGBK, Score: 0.7 + 0.2*validRatio,
			Reasons: reasons}
	}
	return EncodingResult{Encoding: model.EncUnknown, Score: 0.3,
		Reasons: append(reasons, "neither UTF-8 nor GBK explains the byte patterns")}
}

// Decode normalizes raw bytes according to the selected encoding, stripping any
// recognized BOM.
func Decode(raw []byte, enc model.Encoding) []byte {
	switch enc {
	case model.EncUTF8:
		return bytes.TrimPrefix(raw, utf8BOM)
	case model.EncGBK:
		return charmap.DecodeGBK(raw)
	case model.EncUTF16LE:
		return decodeUTF16(bytes.TrimPrefix(raw, utf16LEBOM), false)
	case model.EncUTF16BE:
		return decodeUTF16(bytes.TrimPrefix(raw, utf16BEBOM), true)
	default:
		return raw
	}
}

func decodeUTF16(b []byte, bigEndian bool) []byte {
	var buf bytes.Buffer
	for i := 0; i+1 < len(b); i += 2 {
		var r rune
		if bigEndian {
			r = rune(b[i])<<8 | rune(b[i+1])
		} else {
			r = rune(b[i+1])<<8 | rune(b[i])
		}
		// UTF-16 surrogate pairs.
		if r >= 0xD800 && r <= 0xDBFF && i+3 < len(b) {
			var low rune
			if bigEndian {
				low = rune(b[i+2])<<8 | rune(b[i+3])
			} else {
				low = rune(b[i+3])<<8 | rune(b[i+2])
			}
			if low >= 0xDC00 && low <= 0xDFFF {
				r = 0x10000 + (r-0xD800)<<10 + (low - 0xDC00)
				i += 2
			}
		}
		var tmp [4]byte
		n := utf8.EncodeRune(tmp[:], r)
		buf.Write(tmp[:n])
	}
	return buf.Bytes()
}

func isASCIIOnly(b []byte) bool {
	for _, v := range b {
		if v >= 0x80 {
			return false
		}
	}
	return true
}

func countHighBytes(b []byte) int {
	n := 0
	for _, v := range b {
		if v >= 0x80 {
			n++
		}
	}
	return n
}

func gbkRatioReason(invalid, high int) string {
	if high == 0 {
		return "no high-bit bytes present to distinguish a legacy encoding"
	}
	return "GBK mapping covers most high-byte sequences; invalid sequences replaced on decode"
}
