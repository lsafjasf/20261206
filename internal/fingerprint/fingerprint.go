// Package fingerprint builds content fingerprints used for exact-match
// (SHA-256) and near-duplicate detection (64-bit SimHash over word shingles).
package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"hash/fnv"
	"math/bits"
	"strings"
	"unicode"

	"datasentinel/internal/domain"
)

// shingleSize is the word n-gram width used to feed SimHash.
const shingleSize = 3

// Normalize lowercases, strips punctuation and collapses whitespace.
// CJK text has no word spaces, so individual Han runes are treated as tokens.
func Normalize(text string) []string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		case unicode.Is(unicode.Han, r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Fields(b.String())
}

// Shingles returns multi-granularity word n-gram hashes (unigram, bigram and
// trigram). Unigrams keep SimHash stable under isolated synonym swaps while
// the larger n-grams preserve word-order information.
func Shingles(tokens []string) []uint64 {
	if len(tokens) < shingleSize {
		return hashTokens(tokens)
	}
	out := make([]uint64, 0, len(tokens)*3)
	for width := 1; width <= shingleSize; width++ {
		for i := 0; i+width <= len(tokens); i++ {
			h := fnv.New64a()
			for j := i; j < i+width; j++ {
				_, _ = h.Write([]byte(tokens[j]))
				_, _ = h.Write([]byte{0})
			}
			out = append(out, h.Sum64())
		}
	}
	return out
}

func hashTokens(tokens []string) []uint64 {
	out := make([]uint64, 0, len(tokens))
	for _, tok := range tokens {
		h := fnv.New64a()
		_, _ = h.Write([]byte(tok))
		out = append(out, h.Sum64())
	}
	return out
}

// SimHash folds every shingle hash into one 64-bit fingerprint by
// accumulating per-bit vote counts.
func SimHash(shingles []uint64) uint64 {
	var votes [64]int
	for _, sh := range shingles {
		for bit := 0; bit < 64; bit++ {
			if sh&(1<<bit) != 0 {
				votes[bit]++
			} else {
				votes[bit]--
			}
		}
	}
	var hash uint64
	for bit := 0; bit < 64; bit++ {
		if votes[bit] > 0 {
			hash |= 1 << bit
		}
	}
	return hash
}

// Hamming reports the number of differing bits between two SimHash values.
func Hamming(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

// Build computes the full fingerprint of a piece of content.
func Build(content string) domain.Fingerprint {
	sum := sha256.Sum256([]byte(content))
	tokens := Normalize(content)
	shingles := Shingles(tokens)
	return domain.Fingerprint{
		ContentSHA256: hex.EncodeToString(sum[:]),
		SimHash:       SimHash(shingles),
		TokenCount:    len(tokens),
	}
}

// Jaccard measures shingle overlap, useful as a secondary similarity signal.
func Jaccard(a, b []uint64) (shared, total int) {
	setA := make(map[uint64]struct{}, len(a))
	for _, v := range a {
		setA[v] = struct{}{}
	}
	setB := make(map[uint64]struct{}, len(b))
	for _, v := range b {
		setB[v] = struct{}{}
	}
	union := make(map[uint64]struct{}, len(setA)+len(setB))
	for v := range setA {
		union[v] = struct{}{}
	}
	for v := range setB {
		union[v] = struct{}{}
		if _, ok := setA[v]; ok {
			shared++
		}
	}
	return shared, len(union)
}

// TokenJaccard measures normalized-word-set overlap, which stays high for a
// rewrite that swaps only a minority of words. Returned as a ratio in [0,1].
func TokenJaccard(a, b []string) float64 {
	setA := make(map[string]struct{}, len(a))
	for _, v := range a {
		setA[v] = struct{}{}
	}
	setB := make(map[string]struct{}, len(b))
	for _, v := range b {
		setB[v] = struct{}{}
	}
	union := make(map[string]struct{}, len(setA)+len(setB))
	for v := range setA {
		union[v] = struct{}{}
	}
	shared := 0
	for v := range setB {
		union[v] = struct{}{}
		if _, ok := setA[v]; ok {
			shared++
		}
	}
	if len(union) == 0 {
		return 0
	}
	return float64(shared) / float64(len(union))
}
