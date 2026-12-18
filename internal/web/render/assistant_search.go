package render

// AssistantSearchData is the answer of a search across every assistant's
// thread, the rows the search sheet lists.
type AssistantSearchData struct {
	Query string
	Hits  []AssistantSearchHit
	// More counts the hits past the bound the list stops at.
	More int
}

// AssistantSearchHit is one message or assistant name that carries the word.
// URL opens its thread on it.
type AssistantSearchHit struct {
	Title   string
	URL     string
	Who     string
	Created string
	Before  string
	Match   string
	After   string
}
