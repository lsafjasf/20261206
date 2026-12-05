package main

import (
	"time"
)

type CheckEntry struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type ScenarioCheck struct {
	PairID string `json:"pairId"`
	OK     bool   `json:"ok"`
}

type CheckReport struct {
	DataDir   string          `json:"dataDir"`
	CheckedAt time.Time       `json:"checkedAt"`
	OK        bool            `json:"ok"`
	Checks    []CheckEntry    `json:"checks"`
	Counts    map[string]int  `json:"counts"`
	Scenarios []ScenarioCheck `json:"scenarios"`
	Failures  []string        `json:"failures"`
}

type ledger struct {
	models      []Model
	identities  []IdentityRecord
	sources     []Source
	pairs       []Pair
	reasons     []PreferenceReason
	consistency []ConsistencyRecord
	reviews     []ManualReview
	leases      []Lease
}

var requiredCollections = []string{
	"models", "identity-sealed", "sources", "pairs",
	"preference-reasons", "consistency", "manual-reviews", "leases",
}

func loadLedger(store *Store) (*ledger, []string) {
	l := &ledger{}
	var missing []string
	loads := map[string]func() error{
		"models":             func() error { return store.Load("models", &l.models) },
		"identity-sealed":    func() error { return store.Load("identity-sealed", &l.identities) },
		"sources":            func() error { return store.Load("sources", &l.sources) },
		"pairs":              func() error { return store.Load("pairs", &l.pairs) },
		"preference-reasons": func() error { return store.Load("preference-reasons", &l.reasons) },
		"consistency":        func() error { return store.Load("consistency", &l.consistency) },
		"manual-reviews":     func() error { return store.Load("manual-reviews", &l.reviews) },
		"leases":             func() error { return store.Load("leases", &l.leases) },
	}
	for _, name := range requiredCollections {
		if err := loads[name](); err != nil {
			missing = append(missing, name)
		}
	}
	return l, missing
}

func uniqueKeys[T any](items []T, key func(T) string) bool {
	seen := map[string]struct{}{}
	for _, it := range items {
		k := key(it)
		if _, dup := seen[k]; dup {
			return false
		}
		seen[k] = struct{}{}
	}
	return true
}
