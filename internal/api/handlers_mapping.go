package api

import (
	"net/http"
	"strconv"

	"termsvc/internal/dictionary"
)

type mappingRef struct {
	LanguagePair string
	Domain       string
}

func mappingFromPath(r *http.Request) mappingRef {
	return mappingRef{
		LanguagePair: r.PathValue("lp"),
		Domain:       r.PathValue("domain"),
	}
}

func (s *Server) initMapping(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LanguagePair string `json:"languagePair"`
		Domain       string `json:"domain"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	state, err := s.Dict.InitMapping(req.LanguagePair, req.Domain)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, state)
}

func (s *Server) listMappings(w http.ResponseWriter, _ *http.Request) {
	states, err := s.Dict.ListMappings()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, states)
}

func (s *Server) getMapping(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	state, err := s.Dict.GetMapping(ref.LanguagePair, ref.Domain)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	var req dictionary.SubmitRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	req.LanguagePair, req.Domain = ref.LanguagePair, ref.Domain
	result, err := s.Dict.Submit(req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusAccepted
	if result.Quarantined {
		status = http.StatusConflict
	}
	writeJSON(w, status, result)
}

func (s *Server) approve(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	var req dictionary.ApprovalRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	req.LanguagePair, req.Domain = ref.LanguagePair, ref.Domain
	result, err := s.Dict.Approve(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) conflicts(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	state, err := s.Dict.GetMapping(ref.LanguagePair, ref.Domain)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":   state.Version,
		"conflicts": state.Conflicts,
	})
}

func (s *Server) resolveConflict(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	var req struct {
		Actor string `json:"actor"`
		Note  string `json:"note"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	state, err := s.Dict.ResolveConflict(ref.LanguagePair, ref.Domain,
		r.PathValue("id"), req.Actor, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) listVersions(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	versions, err := s.Dict.Versions(ref.LanguagePair, ref.Domain)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		writeError(w, err)
		return
	}
	archive, err := s.Dict.Archive(ref.LanguagePair, ref.Domain, version)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, archive)
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	ref := mappingFromPath(r)
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		Actor string `json:"actor"`
		Note  string `json:"note"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	archive, err := s.Dict.Rollback(ref.LanguagePair, ref.Domain, version, req.Actor, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, archive)
}
