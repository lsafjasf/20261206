package mockdata

// Citation is a reference attached to an old answer.
type Citation struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	URL             string   `json:"url"`
	Title           string   `json:"title"`
	Publisher       string   `json:"publisher,omitempty"`
	PublishedAt     string   `json:"published_at,omitempty"`
	DOI             string   `json:"doi,omitempty"`
	ArticleID       string   `json:"article_id,omitempty"`
	KeyFacts        []string `json:"key_facts,omitempty"`
	ExpectedExcerpt string   `json:"expected_excerpt,omitempty"`
}

// Answer is an old answer whose citations may be dead.
type Answer struct {
	ID        string     `json:"answer_id"`
	Question  string     `json:"question"`
	Text      string     `json:"text"`
	Citations []Citation `json:"citations"`
}

// Source is a candidate replacement source served by the local mock.
type Source struct {
	ID             string   `json:"id"`
	CitationID     string   `json:"citation_id"`
	URL            string   `json:"url"`
	Kind           string   `json:"kind"` // mirror | redirect | candidate
	Title          string   `json:"title"`
	Publisher      string   `json:"publisher"`
	PublishedAt    string   `json:"published_at"`
	DOI            string   `json:"doi,omitempty"`
	ArticleID      string   `json:"article_id,omitempty"`
	Authors        []string `json:"authors,omitempty"`
	Excerpt        string   `json:"excerpt,omitempty"`
	KeyFacts       []string `json:"key_facts,omitempty"`
	EquivalenceKey string   `json:"equivalence_key,omitempty"`
	MirrorOf       string   `json:"mirror_of,omitempty"`
	RedirectsTo    string   `json:"redirects_to,omitempty"`
}

// CitationRecord describes the mock behaviour of an original citation URL.
type CitationRecord struct {
	URL        string `json:"url"`
	StatusCode int    `json:"status_code"`
	Body       string `json:"body"`
}

// Page is the payload returned for a reachable mock page.
type Page struct {
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Publisher   string   `json:"publisher"`
	PublishedAt string   `json:"published_at"`
	DOI         string   `json:"doi,omitempty"`
	ArticleID   string   `json:"article_id,omitempty"`
	Excerpt     string   `json:"excerpt,omitempty"`
	KeyFacts    []string `json:"key_facts,omitempty"`
	Kind        string   `json:"kind"`
}

// Fixture bundles every static piece of the local mock environment.
type Fixture struct {
	BaseURL         string           `json:"base_url"`
	Answers         []Answer         `json:"answers"`
	Sources         []Source         `json:"sources"`
	CitationRecords []CitationRecord `json:"citation_records"`
}
