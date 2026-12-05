package engine

import (
	"time"

	"factcheck/internal/domain"
)

// QueryContext captures the conditions under which evidence is evaluated.
type QueryContext struct {
	AsOf   time.Time `json:"asOf"`
	Region string    `json:"region"`
}

// Applicability records whether an evidence item is usable under the query.
type Applicability struct {
	Applicable    bool     `json:"applicable"`
	Reasons       []string `json:"reasons"`
	MatchedRegion string   `json:"matchedRegion,omitempty"`
}

// EvidenceItem is one decorated entry in a recomputed evidence chain.
type EvidenceItem struct {
	EvidenceID    string          `json:"evidenceId"`
	SourceID      string          `json:"sourceId"`
	SourceName    string          `json:"sourceName"`
	SourceVersion string          `json:"sourceVersion"`
	Published     time.Time       `json:"published"`
	Stance        domain.Stance   `json:"stance"`
	Quote         string          `json:"quote"`
	RecordedAt    time.Time       `json:"recordedAt"`
	Retracted     bool            `json:"retracted"`
	Retraction    *RetractionView `json:"retraction,omitempty"`
	Applicability Applicability   `json:"applicability"`
}

// RetractionView exposes withdrawal metadata without dropping the evidence.
type RetractionView struct {
	RetractionID string    `json:"retractionId"`
	RetractedAt  time.Time `json:"retractedAt"`
	Reason       string    `json:"reason"`
}

// ArchivedView keeps old conclusions visible but clearly superseded.
type ArchivedView struct {
	ID           string    `json:"id"`
	Verdict      string    `json:"verdict"`
	Rationale    string    `json:"rationale"`
	DecidedAt    time.Time `json:"decidedAt"`
	SupersededAt time.Time `json:"supersededAt,omitempty"`
}

// SentenceReport is one sentence's independently recomputed chain.
type SentenceReport struct {
	SentenceID   string         `json:"sentenceId"`
	SentenceText string         `json:"sentenceText"`
	Query        QueryContext   `json:"query"`
	Supporting   []EvidenceItem `json:"supporting"`
	Refuting     []EvidenceItem `json:"refuting"`
	Conflict     ConflictState  `json:"conflict"`
	Archived     []ArchivedView `json:"archivedConclusions"`
}

// ConflictState describes the side-by-side conflict without forcing a winner.
type ConflictState struct {
	HasConflict            bool `json:"hasConflict"`
	ApplicableSupportCount int  `json:"applicableSupportCount"`
	ApplicableRefuteCount  int  `json:"applicableRefuteCount"`
	RetractedCount         int  `json:"retractedCount"`
	InapplicableCount      int  `json:"inapplicableCount"`
}

// ClaimReport groups per-sentence chains under one claim.
type ClaimReport struct {
	ClaimID   string           `json:"claimId"`
	Text      string           `json:"text"`
	Sentences []SentenceReport `json:"sentences"`
}

// Engine recomputes chains from immutable mock data.
type Engine struct {
	data *domain.Dataset
}

func New(data *domain.Dataset) *Engine {
	return &Engine{data: data}
}

// RecomputeClaim rebuilds every sentence chain from scratch.
func (e *Engine) RecomputeClaim(claimID string, q QueryContext) (*ClaimReport, bool) {
	var claim domain.Claim
	found := false
	for _, c := range e.data.Claims {
		if c.ID == claimID {
			claim = c
			found = true
			break
		}
	}
	if !found {
		return nil, false
	}
	report := &ClaimReport{ClaimID: claim.ID, Text: claim.Text}
	for _, sid := range claim.SentenceIDs {
		report.Sentences = append(report.Sentences, e.recomputeSentence(sid, q))
	}
	return report, true
}

func (e *Engine) recomputeSentence(sentenceID string, q QueryContext) SentenceReport {
	report := SentenceReport{
		SentenceID: sentenceID,
		Query:      q,
		Supporting: []EvidenceItem{},
		Refuting:   []EvidenceItem{},
		Archived:   []ArchivedView{},
	}
	for _, s := range e.data.Sentences {
		if s.ID == sentenceID {
			report.SentenceText = s.Text
			break
		}
	}
	for _, ev := range e.data.Evidence {
		if ev.SentenceID != sentenceID {
			continue
		}
		item := e.decorate(ev, q)
		if ev.Stance == domain.StanceRefute {
			report.Refuting = append(report.Refuting, item)
		} else {
			report.Supporting = append(report.Supporting, item)
		}
		e.tally(&report.Conflict, item)
	}
	for _, arc := range e.data.ArchivedConclusions {
		if arc.SentenceID == sentenceID {
			report.Archived = append(report.Archived, ArchivedView{
				ID:           arc.ID,
				Verdict:      arc.Verdict,
				Rationale:    arc.Rationale,
				DecidedAt:    arc.DecidedAt,
				SupersededAt: arc.SupersededAt,
			})
		}
	}
	report.Conflict.HasConflict = report.Conflict.ApplicableSupportCount > 0 &&
		report.Conflict.ApplicableRefuteCount > 0
	return report
}

func (e *Engine) decorate(ev domain.Evidence, q QueryContext) EvidenceItem {
	item := EvidenceItem{
		EvidenceID: ev.ID,
		SourceID:   ev.SourceID,
		Stance:     ev.Stance,
		Quote:      ev.Quote,
		RecordedAt: ev.RecordedAt,
	}
	for _, src := range e.data.Sources {
		if src.ID == ev.SourceID && src.Version == ev.Version {
			item.SourceName = src.Name
			item.SourceVersion = src.Version
			item.Published = src.Published
			break
		}
	}
	for _, r := range e.data.Retractions {
		if r.SourceID == ev.SourceID && r.SourceVersion == ev.Version {
			item.Retracted = true
			item.Retraction = &RetractionView{
				RetractionID: r.ID,
				RetractedAt:  r.RetractedAt,
				Reason:       r.Reason,
			}
			break
		}
	}
	item.Applicability = evaluateApplicability(ev, item, q)
	return item
}

func evaluateApplicability(ev domain.Evidence, item EvidenceItem, q QueryContext) Applicability {
	app := Applicability{Applicable: true, Reasons: []string{}}
	if item.Retracted && !q.AsOf.Before(item.Retraction.RetractedAt) {
		app.Applicable = false
		app.Reasons = append(app.Reasons, "source version was retracted at query time")
	}
	if !q.AsOf.IsZero() && item.Published.After(q.AsOf) {
		app.Applicable = false
		app.Reasons = append(app.Reasons, "source published after query as-of time")
	}
	if q.Region != "" {
		matched := false
		for _, r := range ev.Regions {
			if r == q.Region {
				matched = true
				app.MatchedRegion = r
				break
			}
		}
		if !matched {
			app.Applicable = false
			app.Reasons = append(app.Reasons, "evidence regions do not include query region: "+q.Region)
		}
	}
	return app
}

func (e *Engine) tally(state *ConflictState, item EvidenceItem) {
	if item.Retracted {
		state.RetractedCount++
	}
	if !item.Applicability.Applicable {
		state.InapplicableCount++
		return
	}
	if item.Stance == domain.StanceRefute {
		state.ApplicableRefuteCount++
	} else {
		state.ApplicableSupportCount++
	}
}
