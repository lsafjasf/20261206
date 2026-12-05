package server

import (
	"math/rand/v2"

	"riskguard/internal/mock"
	"riskguard/internal/policy"
)

func generateMockRequests(seed int64, variantsPerGroup int, includeAdversary bool) []policy.Request {
	rng := rand.New(rand.NewPCG(uint64(seed), uint64(seed+1)))
	requests := mock.Generate(rng, variantsPerGroup)
	if includeAdversary {
		requests = append(requests, mock.RenderAdversarial()...)
	}
	return requests
}
