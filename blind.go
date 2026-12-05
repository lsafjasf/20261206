package main

type BlindAnswerView struct {
	Label   string   `json:"label"`
	Text    string   `json:"text"`
	Sources []Source `json:"sources,omitempty"`
}

type BlindQueryView struct {
	PairID       string            `json:"pairId"`
	Question     string            `json:"question"`
	Answers      []BlindAnswerView `json:"answers"`
	IdentityNote string            `json:"identityNote"`
}

func blindAnswer(label string, a Answer, sources map[string]Source) BlindAnswerView {
	view := BlindAnswerView{Label: label, Text: a.Text}
	for _, id := range a.SourceIDs {
		if s, ok := sources[id]; ok {
			view.Sources = append(view.Sources, s)
		}
	}
	return view
}

func BlindQuery(p Pair, sources []Source) BlindQueryView {
	byID := make(map[string]Source, len(sources))
	for _, s := range sources {
		byID[s.ID] = s
	}
	return BlindQueryView{
		PairID:   p.ID,
		Question: p.Question,
		Answers: []BlindAnswerView{
			blindAnswer("回答A", p.A, byID),
			blindAnswer("回答B", p.B, byID),
		},
		IdentityNote: "模型身份已隐藏并封存，评审完成后方可解封",
	}
}
