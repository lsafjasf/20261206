package index

import (
	"strings"
	"unicode"
)

// Tokenize normalizes text into searchable tokens. Latin words and numbers are
// kept whole; CJK runs additionally produce unigrams and adjacent bigrams so
// that Chinese queries match without a segmentation dictionary.
func Tokenize(text string) map[string]int {
	tokens := map[string]int{}
	text = strings.ToLower(text)

	var latin strings.Builder
	flushLatin := func() {
		if latin.Len() > 0 {
			tokens[latin.String()]++
			latin.Reset()
		}
	}

	var cjk []rune
	flushCJK := func() {
		if len(cjk) == 0 {
			return
		}
		for _, r := range cjk {
			tokens[string(r)]++
		}
		for i := 0; i+1 < len(cjk); i++ {
			tokens[string(cjk[i:i+2])]++
		}
		cjk = nil
	}

	for _, r := range text {
		switch {
		case isCJK(r):
			flushLatin()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			latin.WriteRune(r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return tokens
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han) ||
		(r >= 0x3040 && r <= 0x30FF) || // kana
		(r >= 0xAC00 && r <= 0xD7AF) // hangul syllables
}
