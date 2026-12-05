package vector

// RNG is a deterministic mulberry32 pseudo-random generator. All simulation
// jitter and mock generation flows through seeded RNGs so a scenario run is
// reproducible byte-for-byte apart from explicit wall-clock fields.
type RNG struct {
	state uint64
}

// NewRNG creates a generator seeded with seed.
func NewRNG(seed int64) *RNG {
	return &RNG{state: uint64(seed) + 0x9E3779B97F4A7C15}
}

// Uint64 returns the next pseudo-random uint64.
func (r *RNG) Uint64() uint64 {
	r.state += 0x9E3779B97F4A7C15
	z := r.state
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

// Float64 returns a value in [0,1).
func (r *RNG) Float64() float64 {
	return float64(r.Uint64()>>11) / float64(1<<53)
}

// Intn returns a value in [0,n).
func (r *RNG) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	return int(r.Uint64() % uint64(n))
}

// Jitter returns a multiplicative factor in [1-ratio, 1+ratio].
func (r *RNG) Jitter(ratio float64) float64 {
	return 1 + (r.Float64()*2-1)*ratio
}

// Floatn returns a deterministic float in [min,max).
func (r *RNG) Floatn(min, max float64) float64 {
	return min + r.Float64()*(max-min)
}
