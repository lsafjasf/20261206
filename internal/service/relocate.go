package service

import (
	"fmt"

	"deprecatedapi/internal/catalog"
	"deprecatedapi/internal/model"
)

type RelocateMove struct {
	SymbolID        string            `json:"symbolId"`
	FromRepoVersion string            `json:"fromRepoVersion"`
	ToRepoVersion   string            `json:"toRepoVersion"`
	FromDefinition  *model.Definition `json:"fromDefinition,omitempty"`
}

type RelocateRequest struct {
	SymbolID        string            `json:"symbolId"`
	FromRepoVersion string            `json:"fromRepoVersion"`
	ToRepoVersion   string            `json:"toRepoVersion"`
	FromDefinition  *model.Definition `json:"fromDefinition,omitempty"`
	Moves           []RelocateMove    `json:"moves,omitempty"`
}

func (s *Service) Relocate(request RelocateRequest) ([]catalog.Relocation, error) {
	moves := request.Moves
	if len(moves) == 0 {
		moves = []RelocateMove{{
			SymbolID:        request.SymbolID,
			FromRepoVersion: request.FromRepoVersion,
			ToRepoVersion:   request.ToRepoVersion,
			FromDefinition:  request.FromDefinition,
		}}
	}
	results := make([]catalog.Relocation, 0, len(moves))
	for index, move := range moves {
		if move.FromRepoVersion == "" || move.ToRepoVersion == "" {
			return nil, badRequest("invalid_relocation",
				fmt.Sprintf("move %d requires fromRepoVersion and toRepoVersion", index))
		}
		symbolID := move.SymbolID
		if symbolID == "" && move.FromDefinition != nil {
			symbol, ok := s.catalog.SymbolAtDefinition(move.FromRepoVersion, *move.FromDefinition)
			if !ok {
				return nil, notFound("source_definition_not_found",
					"old definition entry could not be resolved in source repository version")
			}
			symbolID = symbol.ID
		}
		if symbolID == "" {
			return nil, badRequest("missing_symbol_id",
				fmt.Sprintf("move %d requires symbolId or fromDefinition", index))
		}
		relocation, err := s.catalog.Relocate(symbolID, move.FromRepoVersion, move.ToRepoVersion)
		if err != nil {
			return nil, unprocessable("relocation_failed", err.Error())
		}
		results = append(results, relocation)
	}
	return results, nil
}
