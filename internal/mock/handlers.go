package mock

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"
)

// authenticate checks X-Caller / X-Token headers and returns the
// caller and whether the requested permission is granted.
func (s *Server) authenticate(r *http.Request, perm string) (*Caller, bool) {
	name := r.Header.Get("X-Caller")
	token := r.Header.Get("X-Token")
	if name == "" || token == "" {
		return nil, false
	}
	for i := range s.auth.Callers {
		c := &s.auth.Callers[i]
		if c.Name != name || c.Token != token {
			continue
		}
		for _, p := range c.Permissions {
			if p == perm || p == "*" {
				return c, true
			}
		}
		return c, false // known caller, missing permission
	}
	return nil, false
}

func (s *Server) recordReceipt(rec Receipt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(s.receiptsPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	data, _ := json.Marshal(rec)
	f.Write(append(data, '\n'))
}

func hashPayload(v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) handleReplayScores(w http.ResponseWriter, r *http.Request) {
	caller, ok := s.authenticate(r, PermReplayScores)
	if !ok {
		name := r.Header.Get("X-Caller")
		s.recordReceipt(Receipt{
			ID: fmt.Sprintf("rcpt-%d", time.Now().UnixNano()),
			At: time.Now(), Caller: name, Action: PermReplayScores,
			Accepted: false, Detail: "authentication or permission check failed",
		})
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}
	var items []CandidateScore
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	s.mu.Lock()
	s.Scores = append(s.Scores, items...)
	s.mu.Unlock()
	rec := Receipt{
		ID: fmt.Sprintf("rcpt-%d", time.Now().UnixNano()),
		At: time.Now(), Caller: caller.Name, Action: PermReplayScores,
		ItemCount: len(items), PayloadHash: hashPayload(items), Accepted: true,
	}
	s.recordReceipt(rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleReplayDisputes(w http.ResponseWriter, r *http.Request) {
	caller, ok := s.authenticate(r, PermReplayDisputes)
	if !ok {
		name := r.Header.Get("X-Caller")
		s.recordReceipt(Receipt{
			ID: fmt.Sprintf("rcpt-%d", time.Now().UnixNano()),
			At: time.Now(), Caller: name, Action: PermReplayDisputes,
			Accepted: false, Detail: "authentication or permission check failed",
		})
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}
	var items []DisputeItem
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	s.mu.Lock()
	s.Disputes = append(s.Disputes, items...)
	s.mu.Unlock()
	rec := Receipt{
		ID: fmt.Sprintf("rcpt-%d", time.Now().UnixNano()),
		At: time.Now(), Caller: caller.Name, Action: PermReplayDisputes,
		ItemCount: len(items), PayloadHash: hashPayload(items), Accepted: true,
	}
	s.recordReceipt(rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleReceipts(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(r, PermReadReceipts); !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}
	data, err := os.ReadFile(s.receiptsPath)
	if os.IsNotExist(err) {
		writeJSON(w, http.StatusOK, []Receipt{})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Write(data)
}
