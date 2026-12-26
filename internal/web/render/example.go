package render

// Example is an example an empty area offers (examples.gohtml): its name, what
// the user gets from it and where it leads.
type Example struct {
	Name  string
	Gives string
	Icon  string
	URL   string
	// Post holds the hidden fields a row with nothing to fill in posts to URL.
	// Without them the row is a link.
	Post map[string]string
}

// CoderPickData is the choice of the coder an example runs on (coder_pick.gohtml).
// The page renders it in a card, the create dialog asks for it with modal=1. A
// pick starts work at once, so a single coder is asked for too.
type CoderPickData struct {
	Page
	Modal   bool
	Heading string
	PostURL string
	// BackURL is the page Cancel leads to.
	BackURL string
	Intro   string
	// Task is what the coder gets at the pick, word for word.
	Task string
	// Uses says which project the pick uses or creates.
	Uses string
	// Fields are the hidden fields a pick posts beside the coder.
	Fields map[string]string
	// Verb stands before each coder's name.
	Verb string
	// Wait is what the dialog says while the pick runs.
	Wait string
	// Error is why the last pick did not start.
	Error  string
	Coders []AssistantCoderOption
}
