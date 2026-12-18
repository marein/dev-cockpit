package render

type AssistantSearchData struct {
	Query string
	Hits  []AssistantSearchHit
	More  int
}

type AssistantSearchHit struct {
	Title   string
	URL     string
	Who     string
	Created string
	Before  string
	Match   string
	After   string
}
