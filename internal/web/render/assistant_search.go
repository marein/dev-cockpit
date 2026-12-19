package render

import "github.com/marein/dev-cockpit/internal/assistant"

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
	Parts   []assistant.Part
}
