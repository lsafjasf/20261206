// Package rewrite hosts the local deterministic mock that carries near-synonym
// rewrites. It produces rewrite records (with diff scope, processing status
// and provenance) and persists them as JSON; it never calls the network.
package rewrite

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"dedupcluster/internal/fingerprint"
	"dedupcluster/internal/model"
	"dedupcluster/internal/store"
)

// RewritesFile is the JSON file holding the mock rewrite ledger.
const RewritesFile = "rewrites.json"

// Behavior names accepted by the mock.
const (
	BehaviorParaphrase = "paraphrase" // 近义改写，语言与权限保持不变
	BehaviorExact      = "exact"      // 原样返回（精确重复血缘）
	BehaviorLangShift  = "lang_shift" // 跨语言改写（暴露语言差异）
	BehaviorPermShift  = "perm_shift" // 仅改变所需权限（暴露权限差异）
	BehaviorFail       = "fail"       // 注入失败，记录 failed 状态
)

// Request is one rewrite job. Text/Lang/Perms are resolved by the caller
// (the API layer looks up the parent sample when only SampleID is given).
type Request struct {
	SampleID       string   `json:"sampleId"`
	RequestID      string   `json:"requestId"`
	AgentID        string   `json:"agentId"`
	Text           string   `json:"text"`
	Lang           string   `json:"lang"`
	Perms          []string `json:"perms"`
	Behavior       string   `json:"behavior"`
	RewrittenLang  string   `json:"rewrittenLang,omitempty"`
	RewrittenPerms []string `json:"rewrittenPerms,omitempty"`
}

type ledgerFile struct {
	NextSeq int                   `json:"nextSeq"`
	Records []model.RewriteRecord `json:"records"`
}

// Mock is the local rewrite provider.
type Mock struct {
	mu       sync.Mutex
	st       *store.Store
	seq      int
	records  []model.RewriteRecord
	behavior string
	now      func() time.Time
}

// Option configures a Mock.
type Option func(*Mock)

// WithClock injects a deterministic clock (tests).
func WithClock(now func() time.Time) Option {
	return func(m *Mock) { m.now = now }
}

// New loads the rewrite ledger from st (if present) and returns a Mock.
func New(st *store.Store, opts ...Option) (*Mock, error) {
	m := &Mock{
		st:       st,
		behavior: BehaviorParaphrase,
		now:      time.Now,
	}
	for _, opt := range opts {
		opt(m)
	}
	var led ledgerFile
	if err := st.ReadJSON(RewritesFile, &led); err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	} else {
		m.seq = led.NextSeq
		m.records = led.Records
	}
	return m, nil
}

// SetDefaultBehavior changes the behavior used when a request omits one.
func (m *Mock) SetDefaultBehavior(b string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.behavior = normalizeBehavior(b)
}

// DefaultBehavior returns the configured default.
func (m *Mock) DefaultBehavior() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.behavior
}

// Records returns a copy of all rewrite records in creation order.
func (m *Mock) Records() []model.RewriteRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.RewriteRecord, len(m.records))
	copy(out, m.records)
	return out
}

// Rewrite executes one job, appends the ledger record and persists it. The
// record is always returned; a failed mock job is represented by
// Status=failed rather than a Go error so callers can persist the outcome.
func (m *Mock) Rewrite(req Request) (*model.RewriteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	behavior := normalizeBehavior(req.Behavior)
	if req.Behavior == "" {
		behavior = m.behavior
	}
	now := m.now()
	m.seq++
	recordID := fmt.Sprintf("rw-%04d", m.seq)

	rec := &model.RewriteRecord{
		ID:             recordID,
		RequestID:      req.RequestID,
		Behavior:       behavior,
		ParentSampleID: req.SampleID,
		OriginalText:   req.Text,
		OriginalLang:   model.NormalizeLang(req.Lang),
		OriginalPerms:  model.NormalizePerms(req.Perms),
		CreatedAt:      now,
		Source: model.Source{
			Kind:      model.SourceMock,
			Ref:       "local-rewrite-mock/v1",
			AgentID:   req.AgentID,
			RequestID: req.RequestID,
			ParentID:  req.SampleID,
			At:        now,
		},
	}
	if req.RequestID == "" {
		rec.Source.RequestID = recordID
	}

	if behavior == BehaviorFail {
		rec.Status = model.RewriteFailed
		rec.FailureReason = "mock injected failure: rewrite provider unavailable"
		m.records = append(m.records, *rec)
		if err := m.persistLocked(); err != nil {
			return nil, err
		}
		return rec, nil
	}

	rewrittenText, rewrittenLang, rewrittenPerms, err := m.generate(behavior, req)
	if err != nil {
		rec.Status = model.RewriteFailed
		rec.FailureReason = err.Error()
		m.records = append(m.records, *rec)
		if perr := m.persistLocked(); perr != nil {
			return nil, perr
		}
		return rec, nil
	}

	rec.Status = model.RewriteReady
	rec.RewrittenText = rewrittenText
	rec.RewrittenLang = rewrittenLang
	rec.RewrittenPerms = rewrittenPerms
	rec.DiffScope = BuildDiffScope(req.Text, rec.OriginalLang, rec.OriginalPerms,
		rewrittenText, rewrittenLang, rewrittenPerms)

	m.records = append(m.records, *rec)
	if err := m.persistLocked(); err != nil {
		return nil, err
	}
	return rec, nil
}

func (m *Mock) generate(behavior string, req Request) (string, string, []string, error) {
	lang := model.NormalizeLang(req.Lang)
	perms := model.NormalizePerms(req.Perms)
	switch behavior {
	case BehaviorExact:
		return req.Text, lang, perms, nil
	case BehaviorParaphrase:
		out := applySynonyms(req.Text, lang, m.seq)
		if out == req.Text {
			marker := "（近义改写）"
			if lang == "en" || looksLatin(req.Text) {
				marker = " (paraphrased)"
			}
			out = strings.TrimSpace(req.Text) + marker
		}
		return out, lang, perms, nil
	case BehaviorLangShift:
		if req.RewrittenLang != "" {
			out, _, _ := translatePhrases(req.Text, lang)
			return out, model.NormalizeLang(req.RewrittenLang), perms, nil
		}
		out, newLang, fullyTranslated := translatePhrases(req.Text, lang)
		if !fullyTranslated {
			return "", "", nil, fmt.Errorf("lang_shift: no bilingual phrase coverage for %q", req.Text)
		}
		return out, newLang, perms, nil
	case BehaviorPermShift:
		newPerms := perms
		if len(req.RewrittenPerms) > 0 {
			newPerms = model.NormalizePerms(req.RewrittenPerms)
		} else {
			newPerms = append(append([]string{}, perms...), inferWritePerms(perms)...)
			newPerms = model.NormalizePerms(newPerms)
		}
		// The permission axis is isolated: wording and language stay exactly
		// the same so the diff scope records only the permission change.
		return req.Text, lang, newPerms, nil
	default:
		return "", "", nil, fmt.Errorf("unknown mock behavior %q", behavior)
	}
}

func inferWritePerms(perms []string) []string {
	for _, p := range perms {
		if strings.HasSuffix(p, ":read") || p == "read" {
			domain := strings.TrimSuffix(p, ":read")
			if domain == "read" {
				return []string{"write"}
			}
			return []string{domain + ":write"}
		}
	}
	return []string{"write"}
}

func normalizeBehavior(b string) string {
	switch b {
	case "", BehaviorParaphrase:
		return BehaviorParaphrase
	case BehaviorExact, BehaviorLangShift, BehaviorPermShift, BehaviorFail:
		return b
	default:
		return b
	}
}

func (m *Mock) persistLocked() error {
	led := ledgerFile{NextSeq: m.seq, Records: m.records}
	return m.st.WriteJSONAtomic(RewritesFile, led)
}

// BuildDiffScope compares an original and rewritten sample and records the
// exact axes that changed (wording / language / permissions).
func BuildDiffScope(origText, origLang string, origPerms []string,
	newText, newLang string, newPerms []string) model.DiffScope {
	origLang = model.NormalizeLang(origLang)
	newLang = model.NormalizeLang(newLang)
	origPerms = model.NormalizePerms(origPerms)
	newPerms = model.NormalizePerms(newPerms)

	langChanged := origLang != newLang
	permChanged := !sameStrings(origPerms, newPerms)
	textChanged := origText != newText

	scope := model.DiffScope{
		TextChanged:  textChanged,
		LangChanged:  langChanged,
		PermsChanged: permChanged,
		AddedPerms:   diffSorted(newPerms, origPerms),
		RemovedPerms: diffSorted(origPerms, newPerms),
	}

	dims := make([]string, 0, 3)
	if textChanged && !langChanged {
		dims = append(dims, "wording")
	}
	if langChanged {
		dims = append(dims, "language")
	}
	if permChanged {
		dims = append(dims, "permissions")
	}
	sort.Strings(dims)
	scope.Dimensions = dims

	if textChanged {
		fo := fingerprint.Compute(origText)
		fn := fingerprint.Compute(newText)
		match := fingerprint.Compare(fo, fn)
		scope.Similarity = round3(match.Score)
		added, removed := featureDiff(fo.FeatureSet, fn.FeatureSet)
		scope.TokenAdded = added
		scope.TokenRemoved = removed
		scope.ChangedTokenCount = len(added) + len(removed)
	} else {
		scope.Similarity = 1
	}
	return scope
}

func featureDiff(a, b map[string]struct{}) (added, removed []string) {
	for f := range b {
		if _, ok := a[f]; !ok {
			added = append(added, displayFeature(f))
		}
	}
	for f := range a {
		if _, ok := b[f]; !ok {
			removed = append(removed, displayFeature(f))
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed
}

func displayFeature(f string) string {
	if len(f) >= 2 && (f[1] == ':') {
		return f[2:]
	}
	return f
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func diffSorted(a, b []string) []string {
	set := make(map[string]struct{}, len(b))
	for _, x := range b {
		set[x] = struct{}{}
	}
	out := make([]string, 0)
	for _, x := range a {
		if _, ok := set[x]; !ok {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func round3(v float64) float64 {
	return float64(int(v*1000+0.5)) / 1000
}
