// Package versionx provides minimal semantic-version parsing and ordering for
// the component versions used by the mock corpus. It uses only the standard
// library.
package versionx

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Version is a parsed dotted numeric version such as "2.0.0".
type Version struct {
	Parts []int
	Raw   string
}

// Parse accepts "1.4.0" and an optional leading "v".
func Parse(raw string) (Version, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if raw == "" {
		return Version{}, fmt.Errorf("empty version")
	}
	segments := strings.Split(raw, ".")
	parts := make([]int, 0, len(segments))
	for _, seg := range segments {
		// Strip any pre-release suffix such as "2.1.0-rc1" for ordering.
		if i := strings.IndexAny(seg, "-+"); i >= 0 {
			seg = seg[:i]
		}
		n, err := strconv.Atoi(seg)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("invalid version %q", raw)
		}
		parts = append(parts, n)
	}
	return Version{Parts: parts, Raw: raw}, nil
}

// Compare returns -1 if a < b, 0 if equal, 1 if a > b. Missing trailing
// segments are treated as zero.
func Compare(a, b string) int {
	va, errA := Parse(a)
	vb, errB := Parse(b)
	if errA != nil && errB != nil {
		return strings.Compare(a, b)
	}
	if errA != nil {
		return -1
	}
	if errB != nil {
		return 1
	}
	n := len(va.Parts)
	if len(vb.Parts) > n {
		n = len(vb.Parts)
	}
	for i := 0; i < n; i++ {
		x, y := 0, 0
		if i < len(va.Parts) {
			x = va.Parts[i]
		}
		if i < len(vb.Parts) {
			y = vb.Parts[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Sort sorts version strings ascending in place and returns the slice.
func Sort(versions []string) []string {
	sort.SliceStable(versions, func(i, j int) bool {
		return Compare(versions[i], versions[j]) < 0
	})
	return versions
}

// Descending returns versions sorted newest first.
func Descending(versions []string) []string {
	out := append([]string(nil), versions...)
	Sort(out)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}
