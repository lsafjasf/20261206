package mock

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"strings"
)

// normal draws a normal sample via Box-Muller. math/rand/v2 has no
// NormalFloat64 helper, so the transform is implemented locally.
func normal(rng *rand.Rand, mean, sd float64) float64 {
	u1, u2 := rng.Float64(), rng.Float64()
	for u1 == 0 {
		u1 = rng.Float64()
	}
	z := math.Sqrt(-2*math.Log(u1)) * math.Cos(2*math.Pi*u2)
	return mean + z*sd
}

func le64(b []byte) uint64 { return binary.LittleEndian.Uint64(b) }

func fnvString(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64()
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	return strings.Join([]string{a, b}, ",")
}
