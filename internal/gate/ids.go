package gate

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync/atomic"
	"time"
)

var fallbackCounter atomic.Uint64

// newID returns a prefixed opaque identifier. Random IDs are used when the
// platform CSPRNG is available; the fallback keeps local tests deterministic.
func newID(prefix string) string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return prefix + "_" + hex.EncodeToString(buf[:])
	}
	n := fallbackCounter.Add(1)
	return fmt.Sprintf("%s_%x%x", prefix, uint64(time.Now().UnixNano()), n)
}
