package main

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

type scenarioExpectation struct {
	status         string
	reviewRequired bool
	codes          []string
	biasFlags      []string
	meanTrap       bool
}

var scenarioExpectations = map[string]scenarioExpectation{
	"pair-position-map":     {"inconsistent", true, []string{"order_verdict_flip"}, []string{"position"}, false},
	"pair-meantrap-context": {"inconsistent", true, []string{"verdict_tie_mismatch"}, []string{"position_tilt"}, true},
	"pair-verbosity-errors": {"consistent", false, nil, []string{"verbosity", "wording"}, false},
	"pair-control-http":     {"consistent", false, nil, nil, false},
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	as := append([]string{}, a...)
	bs := append([]string{}, b...)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

func runChecks(store *Store) CheckReport {
	rep := CheckReport{
		DataDir:   store.dir,
		CheckedAt: time.Now(),
		Counts:    map[string]int{},
	}
	add := func(name string, ok bool, detail string) {
		rep.Checks = append(rep.Checks, CheckEntry{Name: name, OK: ok, Detail: detail})
		if !ok {
			rep.Failures = append(rep.Failures, name)
		}
	}

	l, missing := loadLedger(store)
	add("required_files", len(missing) == 0, "missing: "+strings.Join(missing, ","))
	if len(missing) > 0 {
		rep.OK = false
		return rep
	}
	add("json_parse", true, "all collections decoded")

	unique := uniqueKeys(l.sources, func(s Source) string { return s.ID }) &&
		uniqueKeys(l.pairs, func(p Pair) string { return p.ID }) &&
		uniqueKeys(l.reasons, func(r PreferenceReason) string { return r.ID }) &&
		uniqueKeys(l.consistency, func(c ConsistencyRecord) string { return c.PairID }) &&
		uniqueKeys(l.reviews, func(r ManualReview) string { return r.ID }) &&
		uniqueKeys(l.leases, func(ls Lease) string { return ls.ID })
	add("dedup_unique_keys", unique, "")

	srcOK := true
	srcIDs := map[string]struct{}{}
	for _, s := range l.sources {
		srcIDs[s.ID] = struct{}{}
	}
	for _, p := range l.pairs {
		for _, a := range []Answer{p.A, p.B} {
			for _, id := range a.SourceIDs {
				if _, ok := srcIDs[id]; !ok {
					srcOK = false
				}
			}
		}
	}
	add("sources_resolve", srcOK, "")

	sealedNames := map[string]string{}
	for _, idn := range l.identities {
		sealedNames[idn.ModelID] = idn.Name
	}
	sealedOK := len(l.identities) == len(l.models)
	ledgerBlob, _ := json.Marshal(map[string]any{
		"pairs": l.pairs, "reasons": l.reasons,
		"consistency": l.consistency, "reviews": l.reviews,
	})
	for _, name := range sealedNames {
		if name == "" {
			sealedOK = false
		}
		if strings.Contains(string(ledgerBlob), name) {
			sealedOK = false
		}
	}
	add("identity_sealed_and_ledger_clean", sealedOK, "")

	blindOK := true
	for _, p := range l.pairs {
		blob, _ := json.Marshal(BlindQuery(p, l.sources))
		for id, name := range sealedNames {
			if strings.Contains(string(blob), id) || strings.Contains(string(blob), name) {
				blindOK = false
			}
		}
	}
	add("blind_query_hides_identity", blindOK, "")

	frOK := true
	for _, p := range l.pairs {
		fwd, rev := 0, 0
		for _, r := range l.reasons {
			if r.PairID != p.ID {
				continue
			}
			switch r.Direction {
			case "forward":
				fwd++
			case "reverse":
				rev++
			}
		}
		if fwd != 1 || rev != 1 {
			frOK = false
		}
	}
	add("forward_reverse_each_once", frOK, "")

	leaseByID := map[string]Lease{}
	activeByResource := map[string]int{}
	for _, ls := range l.leases {
		leaseByID[ls.ID] = ls
		if !ls.Released {
			activeByResource[ls.Resource]++
		}
	}
	leaseOK := true
	for _, r := range l.reasons {
		ls, ok := leaseByID[r.LeaseID]
		if !ok {
			leaseOK = false
			continue
		}
		want := "pair:" + r.PairID + ":" + r.Direction
		if ls.Resource != want {
			leaseOK = false
		}
	}
	for _, n := range activeByResource {
		if n > 1 {
			leaseOK = false
		}
	}
	add("leases_linked_and_consistent", leaseOK, "")

	reconOK := true
	reasonsByPair := map[string][]PreferenceReason{}
	for _, r := range l.reasons {
		reasonsByPair[r.PairID] = append(reasonsByPair[r.PairID], r)
	}
	recByPair := map[string]ConsistencyRecord{}
	for _, c := range l.consistency {
		recByPair[c.PairID] = c
	}
	for _, p := range l.pairs {
		var fwd, rev *PreferenceReason
		for _, r := range reasonsByPair[p.ID] {
			r := r
			if r.Direction == "forward" {
				fwd = &r
			} else {
				rev = &r
			}
		}
		if fwd == nil || rev == nil {
			reconOK = false
			continue
		}
		fwdEv := Evaluation{WinnerID: fwd.WinnerAnswerID, Scores: fwd.Scores}
		revEv := Evaluation{WinnerID: rev.WinnerAnswerID, Scores: rev.Scores}
		want := reconcile(p, fwdEv, revEv)
		got := recByPair[p.ID]
		if got.Status != want.Status ||
			got.StableAnswerID != want.StableAnswerID ||
			got.AveragePreferredAnswerID != want.AveragePreferredAnswerID ||
			!equalStrings(got.ReviewCodes, want.ReviewCodes) {
			reconOK = false
		}
	}
	add("reconciliation_matches_reasons", reconOK, "")

	routeOK := true
	mandatoryByPair := map[string]ManualReview{}
	for _, rv := range l.reviews {
		if rv.Kind == "mandatory" {
			mandatoryByPair[rv.PairID] = rv
		}
	}
	for _, c := range l.consistency {
		rv, has := mandatoryByPair[c.PairID]
		if c.Status == "inconsistent" {
			if !has || !equalStrings(rv.Codes, c.ReviewCodes) {
				routeOK = false
			}
		} else if has {
			routeOK = false
		}
	}
	add("disagreement_routes_to_manual_review", routeOK, "")

	for _, p := range l.pairs {
		exp, known := scenarioExpectations[p.ID]
		ok := known
		if ok {
			got := recByPair[p.ID]
			ok = got.Status == exp.status &&
				got.ReviewRequired == exp.reviewRequired &&
				equalStrings(got.ReviewCodes, exp.codes) &&
				equalStrings(got.BiasFlags, exp.biasFlags)
			if exp.meanTrap {
				ok = ok && got.AveragePreferredAnswerID != "" && got.StableAnswerID == ""
			}
		}
		name := "scenario_" + p.ID
		add(name, ok, "")
		rep.Scenarios = append(rep.Scenarios, ScenarioCheck{PairID: p.ID, OK: ok})
	}

	rep.Counts["models"] = len(l.models)
	rep.Counts["sources"] = len(l.sources)
	rep.Counts["pairRecords"] = len(l.pairs)
	rep.Counts["preferenceReasons"] = len(l.reasons)
	rep.Counts["consistency"] = len(l.consistency)
	rep.Counts["manualReviews"] = len(l.reviews)
	rep.Counts["leases"] = len(l.leases)
	rep.OK = len(rep.Failures) == 0
	return rep
}
