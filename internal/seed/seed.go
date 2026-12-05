// Package seed loads a small local fixture set so the service is usable
// immediately: terminology, paragraphs and the regional mock file.
package seed

import (
	"termsvc/internal/dictionary"
	"termsvc/internal/domain"
	"termsvc/internal/regional"
	"termsvc/internal/store"
)

const (
	Pair   = "zh-en"
	Domain = "finance"
)

// RegionalMock is the local-only regional difference fixture.
func RegionalMock() []regional.Entry {
	return []regional.Entry{
		{
			LanguagePair: Pair,
			Domain:       Domain,
			Surface:      "贷款",
			Variants: []regional.Variant{
				{Region: "cn", Translation: "loan", Note: "大陆通用"},
				{Region: "tw", Translation: "loan facility", Note: "台湾常用"},
				{Region: "hk", Translation: "facility", Note: "香港常用"},
			},
		},
		{
			LanguagePair: Pair,
			Domain:       Domain,
			Surface:      "按揭",
			Variants: []regional.Variant{
				{Region: "cn", Translation: "mortgage"},
				{Region: "hk", Translation: "mortgage loan"},
			},
		},
	}
}

// Paragraphs used for affected-paragraph archiving.
func Paragraphs() []domain.Paragraph {
	return []domain.Paragraph{
		{ID: "p-1", LanguagePair: Pair, Domain: Domain,
			Text: "本行对贷款的风险定价与按揭资产质量进行季度复盘。"},
		{ID: "p-2", LanguagePair: Pair, Domain: Domain,
			Text: "信贷委员会审议贷款额度与担保安排，关注坏账率变化。"},
		{ID: "p-3", LanguagePair: Pair, Domain: Domain,
			Text: "Unrelated paragraph about equity research and market making."},
	}
}

// Load installs fixtures when the data directory is empty.
func Load(st *store.Store, dict *dictionary.Service) error {
	if err := regional.EnsureLoaded(st.Root(), RegionalMock()); err != nil {
		return err
	}
	if paragraphs, err := st.LoadParagraphs(); err != nil {
		return err
	} else if len(paragraphs) == 0 {
		if err := st.SaveParagraphs(Paragraphs()); err != nil {
			return err
		}
	}

	if mappings, err := dict.ListMappings(); err != nil {
		return err
	} else if len(mappings) > 0 {
		return nil
	}

	if _, err := dict.InitMapping(Pair, Domain); err != nil {
		return err
	}

	high := dictionary.SubmitRequest{
		LanguagePair:  Pair,
		Domain:        Domain,
		Source:        "贷款",
		Synonyms:      []string{"放款"},
		Abbreviations: []string{"DK"},
		Confidence:    0.91,
		Actor:         "seed",
		Candidates: []domain.Candidate{
			{Translation: "loan", Confidence: 0.95, Source: "glossary"},
			{Translation: "credit", Confidence: 0.7, Source: "legacy"},
		},
	}
	if _, err := dict.Submit(high); err != nil {
		return err
	}

	low := dictionary.SubmitRequest{
		LanguagePair:  Pair,
		Domain:        Domain,
		Source:        "按揭",
		Abbreviations: []string{"MJ"},
		Confidence:    0.42,
		Actor:         "seed",
		Note:          "machine extracted, low confidence",
		Candidates: []domain.Candidate{
			{Translation: "mortgage", Confidence: 0.55, Source: "mt"},
		},
	}
	if _, err := dict.Submit(low); err != nil {
		return err
	}
	return nil
}
