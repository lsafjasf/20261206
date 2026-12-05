package repair

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"citationrepair/internal/mockdata"
)

// Checker performs readback HTTP checks against the local mock.
type Checker struct {
	client *http.Client
	now    func() time.Time
}

// NewChecker builds a checker. Redirects are never auto-followed beyond the
// client policy; the chain is recorded explicitly.
func NewChecker(now func() time.Time) *Checker {
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Checker{client: client, now: now}
}

// Check follows redirects manually and records every hop.
func (c *Checker) Check(rawURL string) CheckResult {
	chain := []string{rawURL}
	current := rawURL
	var body []byte
	var lastStatus int
	var reachable bool

	for hop := 0; hop < 5; hop++ {
		req, err := http.NewRequest(http.MethodGet, current, nil)
		if err != nil {
			return c.failureResult(rawURL, chain, err)
		}
		resp, err := c.client.Do(req)
		if err != nil {
			return c.failureResult(rawURL, chain, err)
		}
		body, _ = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		reachable = true
		lastStatus = resp.StatusCode

		if resp.StatusCode == http.StatusFound ||
			resp.StatusCode == http.StatusMovedPermanently ||
			resp.StatusCode == http.StatusSeeOther ||
			resp.StatusCode == http.StatusTemporaryRedirect ||
			resp.StatusCode == http.StatusPermanentRedirect {
			loc, err := resp.Location()
			if err != nil {
				break
			}
			current = loc.String()
			chain = append(chain, current)
			continue
		}
		break
	}

	sum := sha256.Sum256(body)
	result := CheckResult{
		URL:           rawURL,
		CheckedAt:     c.now().Format(time.RFC3339Nano),
		Method:        http.MethodGet,
		Reachable:     reachable,
		StatusCode:    lastStatus,
		FinalURL:      current,
		RedirectChain: chain,
		ContentSHA256: hex.EncodeToString(sum[:]),
		ContentLength: len(body),
	}
	if lastStatus == http.StatusOK {
		var page mockdata.Page
		if err := json.Unmarshal(body, &page); err == nil {
			result.Title = page.Title
			result.PublishedAt = page.PublishedAt
		}
	}
	return result
}

func (c *Checker) failureResult(rawURL string, chain []string, err error) CheckResult {
	sum := sha256.Sum256([]byte(err.Error()))
	return CheckResult{
		URL:           rawURL,
		CheckedAt:     c.now().Format(time.RFC3339Nano),
		Method:        http.MethodGet,
		Reachable:     false,
		StatusCode:    0,
		FinalURL:      rawURL,
		RedirectChain: chain,
		ContentSHA256: hex.EncodeToString(sum[:]),
		ContentLength: len(err.Error()),
	}
}
