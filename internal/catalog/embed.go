package catalog

import (
	"embed"
	"encoding/json"

	"regressionselector/internal/domain"
)

//go:embed graph.json samples.json history.json tokens.json
var fs embed.FS

func decode(name string, dst any) error {
	data, err := fs.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// Load 读取全部内置目录数据。
func Load() (*domain.Graph, []domain.Sample, []domain.HistoryFailure, []Token, error) {
	var graph domain.Graph
	if err := decode("graph.json", &graph); err != nil {
		return nil, nil, nil, nil, err
	}
	var samples []domain.Sample
	if err := decode("samples.json", &samples); err != nil {
		return nil, nil, nil, nil, err
	}
	var history []domain.HistoryFailure
	if err := decode("history.json", &history); err != nil {
		return nil, nil, nil, nil, err
	}
	var tokens []Token
	if err := decode("tokens.json", &tokens); err != nil {
		return nil, nil, nil, nil, err
	}
	return &graph, samples, history, tokens, nil
}

// Token 是 mock 服务识别的调用方凭证。
type Token struct {
	Token  string   `json:"token"`
	Role   string   `json:"role"`
	Scopes []string `json:"scopes"`
	Active bool     `json:"active"`
}
