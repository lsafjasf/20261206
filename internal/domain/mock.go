package domain

// Contradiction 是本地 mock 返回的一组互相矛盾的引用说明。
type Contradiction struct {
	Key       ChainKey   `json:"key"`
	Citation  Citation   `json:"citation"`
	Positions []Position `json:"positions"`
}

// Position 是一方标注者的说明及其来源与处理状态。
type Position struct {
	AnnotatorID      string           `json:"annotatorId"`
	Verdict          Verdict          `json:"verdict"`
	Reason           string           `json:"reason"`
	Sources          []string         `json:"sources"`
	ProcessingStatus ProcessingStatus `json:"processingStatus"`
}
