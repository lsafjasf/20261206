// Package fingerprint computes language-aware semantic fingerprints for
// evaluation samples using only the Go standard library.
//
// The fingerprint bundle combines three complementary signals:
//   - ExactHash: SHA-256 of the normalized text (exact duplicates);
//   - SimHash:   a 64-bit weighted near-duplicate fingerprint (Hamming);
//   - Features:  Latin word tokens plus Han unigrams/bigrams, compared with
//     the Sørensen–Dice coefficient.
//
// Lexical fingerprints cannot understand a heavy cross-lingual rewrite; those
// edges are supplied by source relationships (rewrite lineage) in the
// cluster service. The fingerprint only decides textual near-duplication.
package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"hash/fnv"
	"math/bits"
	"strings"
	"unicode"
)

// NearThreshold is the default blended score above which two texts are treated
// as lexical near-duplicates. Calibrated on the service fixture set: light
// paraphrases score >= ~0.62 while unrelated prompts stay below ~0.35.
const NearThreshold = 0.60

// SourceFloor is the weaker textual score required for a same-source-relation
// candidate (e.g. same dataset/document) to be considered.
const SourceFloor = 0.45

// Match is the pairwise similarity between two fingerprint bundles.
type Match struct {
	Exact      bool    `json:"exact"`
	Dice       float64 `json:"dice"`
	SimHashSim float64 `json:"simHashSimilarity"`
	Score      float64 `json:"score"`
	Hamming    int     `json:"hammingDistance"`
}

// Fingerprint is the computed bundle for one text.
type Fingerprint struct {
	Normalized string
	ExactHash  string
	SimHash    uint64
	Features   []string
	FeatureSet map[string]struct{}
}

// Normalize folds case and turns punctuation/symbols into separators while
// retaining letters, digits and Han characters.
func Normalize(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	lastSpace := false
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			if !lastSpace {
				b.WriteRune(' ')
			}
			lastSpace = true
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
			lastSpace = false
		default:
			if !lastSpace {
				b.WriteRune(' ')
			}
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Features extracts the lexical feature multiset. Alphabetic/digit runs are
// whole lower-cased words (prefixed "w:"); each maximal Han run emits every
// unigram ("c:") and adjacent bigram ("b:"). This is robust for short
// Chinese prompts where word segmentation is unavailable in the stdlib.
func Features(normalized string) []string {
	features := make([]string, 0, len(normalized)*2)
	for _, field := range strings.Fields(normalized) {
		var han []rune
		var latin strings.Builder
		flushLatin := func() {
			if latin.Len() > 0 {
				features = append(features, "w:"+latin.String())
				latin.Reset()
			}
		}
		flushHan := func() {
			for _, r := range han {
				features = append(features, "c:"+string(r))
			}
			for i := 0; i+1 < len(han); i++ {
				features = append(features, "b:"+string(han[i:i+2]))
			}
			han = nil
		}
		for _, r := range field {
			if unicode.Is(unicode.Han, r) {
				flushLatin()
				han = append(han, r)
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
				flushHan()
				latin.WriteRune(unicode.ToLower(r))
			}
		}
		flushLatin()
		flushHan()
	}
	return features
}

// Compute builds the full fingerprint bundle for raw text.
func Compute(text string) Fingerprint {
	normalized := Normalize(text)
	features := Features(normalized)
	set := make(map[string]struct{}, len(features))
	for _, f := range features {
		set[f] = struct{}{}
	}
	sum := sha256.Sum256([]byte(normalized))
	return Fingerprint{
		Normalized: normalized,
		ExactHash:  hex.EncodeToString(sum[:]),
		SimHash:    simHash(features),
		Features:   features,
		FeatureSet: set,
	}
}

// simHash computes a weighted 64-bit simhash over feature frequencies using
// FNV-1a hashes of each feature.
func simHash(features []string) uint64 {
	weights := make(map[string]int)
	for _, f := range features {
		weights[f]++
	}
	var bits [64]int
	for feature, weight := range weights {
		h := fnv.New64a()
		_, _ = h.Write([]byte(feature))
		hv := h.Sum64()
		for i := 0; i < 64; i++ {
			if hv&(1<<uint(i)) != 0 {
				bits[i] += weight
			} else {
				bits[i] -= weight
			}
		}
	}
	var out uint64
	for i, v := range bits {
		if v > 0 {
			out |= 1 << uint(i)
		}
	}
	return out
}

// HammingDistance returns the bit distance between two simhashes.
func HammingDistance(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

// Dice returns the Sørensen–Dice coefficient of two feature sets.
func Dice(a, b map[string]struct{}) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	inter := 0
	for f := range a {
		if _, ok := b[f]; ok {
			inter++
		}
	}
	return 2 * float64(inter) / float64(len(a)+len(b))
}

// Compare scores two fingerprints. The blended Score is the primary textual
// clustering signal; Dice and SimHash similarity are retained as explainable
// sub-signals.
func Compare(a, b Fingerprint) Match {
	dist := HammingDistance(a.SimHash, b.SimHash)
	simSim := 1 - float64(dist)/64.0
	dice := Dice(a.FeatureSet, b.FeatureSet)
	exact := a.ExactHash != "" && a.ExactHash == b.ExactHash
	score := 0.7*dice + 0.3*simSim
	if exact {
		return Match{Exact: true, Dice: 1, SimHashSim: 1, Score: 1, Hamming: 0}
	}
	if score < 0 {
		score = 0
	}
	if score > 1 {
		score = 1
	}
	return Match{
		Exact:      false,
		Dice:       dice,
		SimHashSim: simSim,
		Score:      score,
		Hamming:    dist,
	}
}

// IsNear reports whether a match crosses the lexical near-duplicate threshold.
func IsNear(m Match) bool {
	return m.Exact || m.Score >= NearThreshold
}
