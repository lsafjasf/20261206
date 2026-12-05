package dictionary

import (
	"strings"

	"termsvc/internal/recall"
)

func foldContains(text, surface string) bool {
	if strings.TrimSpace(surface) == "" {
		return false
	}
	return recall.ContainsSurface(text, surface)
}
